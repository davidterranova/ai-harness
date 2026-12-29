package dispatch

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The challenger's findings handed to the architect (#593): under `auto`, a refinement round with a
// `required` design verdict whose only holds are open `cut` or `escalate` findings moves to the design
// target, and the architect settles each finding. The engine keeps them in a record comment it posts
// before the move (TD-1); each architect round of the same stay reads it (TD-2), and the move out of
// Architecture is held until the design settles each one (TD-4).

// handedFinding is a finding as the record holds it, whole (NFR-1).
type handedFinding struct {
	N        int      `json:"n"`
	Kind     string   `json:"kind"`
	Part     string   `json:"part,omitempty"`
	IDs      []string `json:"ids"`
	Failure  string   `json:"failure"`
	Proposed string   `json:"proposed"`
}

// handedRecord is the record of the findings a refinement round handed to the architect: the findings,
// and the hashes of the design items that already cited one of them when the record was written, which
// settle none (TD-4, EC-13).
type handedRecord struct {
	Findings []handedFinding `json:"findings"`
	Kept     []string        `json:"kept"`
}

// handedVersion is the version of the record's format; a reader ignores any other.
const handedVersion = 1

const handedMarkerFormat = "<!-- ai-harness:handed v=%d entry=%d round=%d data=%s -->"

// handedBody is the whole body of a record comment, anchored at both ends (NFR-2): the one visible line
// of engine text, a blank line and the marker. Base64 holds no `-`, `>` or newline, so no finding text
// can end or break the marker.
var handedBody = regexp.MustCompile(`\A🤖 \*\*Handed to the architect\*\* \(` + "`autonomy: auto`" + `\): [^\n<]*\n\n<!-- ai-harness:handed v=(\d+) entry=(\d+) round=(\d+) data=([A-Za-z0-9+/]*={0,2}) -->\z`)

// handable are the findings of a challenge that the architect may settle: the open `cut` and `escalate`
// ones (A-4), in number order.
func handable(cr *challengeRound) []*challengeFinding {
	if cr == nil || cr.Outcome != ChallengeDone {
		return nil
	}
	var out []*challengeFinding
	for _, f := range cr.Findings {
		if f.Kind == kindCut || f.Kind == kindEscalate {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b *challengeFinding) int { return a.N - b.N })
	return out
}

// openFindingLine is the hold of an open `cut` or `escalate` finding (FR-10 of #438).
func openFindingLine(f *challengeFinding) string {
	return fmt.Sprintf("the challenger's finding F-%d (`%s`) is open", f.N, f.Kind)
}

// newHandedRecord is the record of the findings fs, against the design the description holds (TD-4).
func newHandedRecord(fs []*challengeFinding, design string) handedRecord {
	rec := handedRecord{Findings: []handedFinding{}, Kept: []string{}}
	for _, f := range fs {
		rec.Findings = append(rec.Findings, handedFinding{N: f.N, Kind: f.Kind, Part: strings.TrimSpace(f.Part), IDs: slices.Clone(f.IDs), Failure: f.Failure, Proposed: f.Proposed})
	}
	for _, item := range settlingItems(design) {
		for _, f := range rec.Findings {
			if citesFinding(item, f.N) {
				rec.Kept = append(rec.Kept, itemHash(item))
				break
			}
		}
	}
	return rec
}

// numbers lists the findings as `F-2, F-4`.
func (rec handedRecord) numbers() string {
	var ns []string
	for _, f := range rec.Findings {
		ns = append(ns, fmt.Sprintf("F-%d", f.N))
	}
	return strings.Join(ns, ", ")
}

// comment is the record's comment for the round key.
func (rec handedRecord) comment(key moveKey) (string, error) {
	data, err := json.Marshal(rec)
	if err != nil {
		return "", fmt.Errorf("encode the handed findings: %w", err)
	}
	return fmt.Sprintf("🤖 **Handed to the architect** (`autonomy: auto`): the challenger's findings %s go to the architect, who settles each one.\n\n", rec.numbers()) +
		fmt.Sprintf(handedMarkerFormat, handedVersion, key.entry, key.round, base64.StdEncoding.EncodeToString(data)), nil
}

// parseHanded reads a comment body as a record. ok is false when the body is no record; err is set
// when it has the record's shape but an unknown version or data that does not decode.
func parseHanded(body string) (key moveKey, rec handedRecord, ok bool, err error) {
	m := handedBody.FindStringSubmatch(strings.TrimSpace(nextactions.Strip(body)))
	if m == nil {
		return key, rec, false, nil
	}
	if v, _ := strconv.Atoi(m[1]); v != handedVersion {
		return key, rec, false, fmt.Errorf("unknown version %s of the handed findings' record", m[1])
	}
	key.entry, _ = strconv.ParseInt(m[2], 10, 64)
	key.round, _ = strconv.Atoi(m[3])
	data, err := base64.StdEncoding.DecodeString(m[4])
	if err != nil {
		return key, rec, false, fmt.Errorf("decode the handed findings: %w", err)
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return key, rec, false, fmt.Errorf("decode the handed findings: %w", err)
	}
	return key, rec, true, nil
}

// isHandedRecord tells whether a comment body has the shape of a record, whoever wrote it: the
// discussion leaves it out, as the architect's task holds its findings in their own section.
func isHandedRecord(body string) bool {
	return handedBody.MatchString(strings.TrimSpace(nextactions.Strip(body)))
}

// handedRecordOf is the newest record of the round key among the bot's comments.
func (s *Service) handedRecordOf(number int64, comments []forge.Comment, key moveKey) (handedRecord, bool) {
	for i := len(comments) - 1; i >= 0; i-- {
		c := comments[i]
		if c.Author != s.Bot {
			continue
		}
		k, rec, ok, err := parseHanded(c.Body)
		if err != nil {
			s.Log.Warn("record of handed findings ignored", "issue", number, "comment", c.ID, "error", err)
			continue
		}
		if ok && k == key {
			return rec, true
		}
	}
	return handedRecord{}, false
}

// handedFor is TD-2: the findings an architect round in state design gets, nil when none. They come
// from the newest refinement round only, and only when the engine moved that round to design: its run
// tag, the move marker of that round, then the newest record of that round, all in the bot's comments.
func (s *Service) handedFor(number int64, comments []forge.Comment, w workflow.Workflow, design workflow.State) *handedRecord {
	from := map[string]workflow.State{} // the agent of each state whose design target is design
	for _, st := range w.States {
		if t, ok := w.DesignRequiredTarget(st); ok && t.ID == design.ID && st.OnEnter != nil {
			from[st.OnEnter.Agent] = st
		}
	}
	var key moveKey
	var refine workflow.State
	for i := len(comments) - 1; i >= 0 && refine.ID == ""; i-- {
		if comments[i].Author != s.Bot || unstarted(comments[i]) {
			continue
		}
		m := runMarker.FindStringSubmatch(comments[i].Body)
		if m == nil {
			continue
		}
		if st, ok := from[m[1]]; ok {
			refine = st
			key.entry, _ = strconv.ParseInt(m[2], 10, 64)
			key.round, _ = strconv.Atoi(m[3])
		}
	}
	if refine.ID == "" {
		return nil
	}
	marker := fmt.Sprintf(autoMoveFormat, workflow.EventAutoApproved, refine.ID, design.ID, key.entry, key.round)
	if !slices.ContainsFunc(comments, func(c forge.Comment) bool { return c.Author == s.Bot && strings.Contains(c.Body, marker) }) {
		return nil
	}
	rec, ok := s.handedRecordOf(number, comments, key)
	if !ok || len(rec.Findings) == 0 {
		return nil
	}
	seen := map[int]bool{}
	var once []handedFinding
	for _, f := range rec.Findings {
		if !seen[f.N] {
			seen[f.N] = true
			once = append(once, f)
		}
	}
	slices.SortFunc(once, func(a, b handedFinding) int { return a.N - b.N })
	rec.Findings = once
	return &rec
}

// handFindings is TD-3's step before the move: it posts the record of the findings fs for the round
// key, or finds the one a run of the same round posted (EC-5), and returns the lines of the move note.
// hold is set when the record cannot be written whole (EC-12).
func (s *Service) handFindings(ctx context.Context, number int64, key moveKey, fs []*challengeFinding, design string) (lines []string, hold string) {
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return nil, handedHold(fmt.Sprintf("the comments could not be read: %s", oneLine(err.Error())))
	}
	rec, found := s.handedRecordOf(number, comments, key)
	if !found {
		rec = newHandedRecord(fs, design)
		body, err := rec.comment(key)
		if err != nil {
			return nil, handedHold(oneLine(err.Error()))
		}
		if len(body) > maxCommentBody {
			return nil, handedHold(fmt.Sprintf("their record is %d characters long, more than the %d one comment allows", len(body), maxCommentBody))
		}
		if _, err := s.T.Comment(ctx, number, body); err != nil {
			return nil, handedHold(fmt.Sprintf("the record could not be posted: %s", oneLine(err.Error())))
		}
	}
	for _, f := range rec.Findings {
		lines = append(lines, f.noteLine())
	}
	return lines, ""
}

func handedHold(why string) string {
	return "the challenger's findings could not be handed to the architect (" + why + ")"
}

// noteLine is the finding's line in the move note (FR-4): its number, kind, part, IDs and the first
// line of its failure.
func (f handedFinding) noteLine() string {
	where := strings.Join(f.IDs, ", ")
	if f.Part != "" && !strings.EqualFold(f.Part, "ticket") {
		where = strings.TrimPrefix(where+"; part: "+f.Part, "; ")
	}
	if where != "" {
		where = " (" + where + ")"
	}
	return fmt.Sprintf("**F-%d** `%s`%s: %s", f.N, f.Kind, where, firstLine(f.Failure))
}

// handedPart names the architect's section of handed findings in a task.
const handedPart = "the challenger's findings to settle"

// handedSection is the section of the architect's task that holds the handed findings whole (FR-5,
// FR-7). It is fixed, so the task's fit never cuts it (NFR-1).
func handedSection(rec *handedRecord) section {
	var b strings.Builder
	b.WriteString("\n### Challenger findings to settle\n\nThe engine moved this ticket here under `autonomy: auto` with these findings of the challenger open: no person decided them. Settle each one in your design in one of three ways:\n\n")
	b.WriteString("- a decision TD-n of \"Agreed decisions\" that cites its `F-n`: a `cut` you accept is a TD-n that names the FR, EC and AC IDs that leave the scope and why; a finding you reject is a TD-n that says why;\n")
	b.WriteString("- a question in the ❓ flow (`NEEDS_INPUT:`), when only a person can decide it;\n")
	b.WriteString("- a `(decide)` item of \"Risks and open questions\" that cites its `F-n`.\n\n")
	b.WriteString("A `(noted)` item settles no finding, and neither does an item kept word for word from the design the ticket held before. Under `autonomy: auto`, a finding that no new decision and no open risk cites holds the ticket in Architecture.\n")
	for _, f := range rec.Findings {
		fmt.Fprintf(&b, "\n#### F-%d (%s)\n\n", f.N, f.Kind)
		if f.Part != "" {
			fmt.Fprintf(&b, "Part: %s\n\n", f.Part)
		}
		fmt.Fprintf(&b, "IDs: %s\n\nFailure: %s\n\nProposed:\n\n%s\n", strings.Join(f.IDs, ", "), f.Failure, f.Proposed)
	}
	return fixed(handedPart, "", b.String())
}

// designItem is a top-level `- ` item of a section, with its nested lines.
var designItem = regexp.MustCompile(`(?m)^- .*(?:\n(?:[ \t]+.*|[ \t]*))*`)

// sectionItems are the top-level items of a design section, each trimmed.
func sectionItems(text string) []string {
	var out []string
	for _, it := range designItem.FindAllString(text, -1) {
		out = append(out, strings.TrimSpace(it))
	}
	return out
}

// settlingItems are the items of a design that can settle a handed finding (TD-4): every item of
// "Agreed decisions", and the items of "Risks and open questions" not marked `(noted)` (EC-8).
func settlingItems(design string) []string {
	out := sectionItems(designSection(design, "### Agreed decisions"))
	for _, it := range sectionItems(designSection(design, "### Risks and open questions")) {
		if !notedRisk.MatchString(it) {
			out = append(out, it)
		}
	}
	return out
}

// citesFinding tells whether text cites F-n as a whole word.
func citesFinding(text string, n int) bool {
	return regexp.MustCompile(`\bF-` + strconv.Itoa(n) + `\b`).MatchString(text)
}

// itemHash is the first 16 hex digits of the SHA-256 of an item's trimmed text.
func itemHash(item string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(item)))
	return hex.EncodeToString(sum[:])[:16]
}

// handedHolds is TD-4's hold, empty when the design settles each handed finding: a new item that may
// settle one cites it. It names the first finding left unsettled.
func handedHolds(design string, rec *handedRecord) []string {
	if f, ok := unsettled(design, rec); ok {
		return []string{fmt.Sprintf("the challenger's finding F-%d (`%s`), handed to the architect, is settled by no decision and no open risk of the design", f.N, f.Kind)}
	}
	return nil
}

// unsettled is the first handed finding that no new settling item of the design cites.
func unsettled(design string, rec *handedRecord) (handedFinding, bool) {
	if rec == nil {
		return handedFinding{}, false
	}
	var fresh []string
	for _, it := range settlingItems(design) {
		if !slices.Contains(rec.Kept, itemHash(it)) {
			fresh = append(fresh, it)
		}
	}
	for _, f := range rec.Findings {
		if !slices.ContainsFunc(fresh, func(it string) bool { return citesFinding(it, f.N) }) {
			return f, true
		}
	}
	return handedFinding{}, false
}

var noteNumber = regexp.MustCompile(`^\*\*(F-\d+)\*\*`)

// handedNumbers lists the findings of the move note's lines as `F-2,F-4`, for the log (NFR-4).
func handedNumbers(lines []string) string {
	var ns []string
	for _, l := range lines {
		if m := noteNumber.FindStringSubmatch(l); m != nil {
			ns = append(ns, m[1])
		}
	}
	return strings.Join(ns, ",")
}

// withHanded puts the section of the handed findings in an architect's task, right after the refined
// ticket (FR-5); with none, the task is unchanged (FR-6).
func withHanded(t task, rec *handedRecord) task {
	if rec == nil || len(rec.Findings) == 0 {
		return t
	}
	at := len(t)
	for i, s := range t {
		if s.name == refinedPart {
			at = i + 1
			break
		}
	}
	out := make(task, 0, len(t)+1)
	out = append(append(append(out, t[:at]...), handedSection(rec)), t[at:]...)
	return out
}
