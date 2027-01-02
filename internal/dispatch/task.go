package dispatch

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// The cut ranks of the sections that may be shortened, in the order of A-1: fit shortens the lowest
// rank first, and goes on to the next only once a section of that rank is left out. A fixed section
// has no rank (0). rankRefined, rankSplit and rankOriginal have no section in the implementer's round:
// the refiner's, the challenger's and the architect's tasks use them.
const (
	// rankSources is the retro's evidence from other repositories (#840): cut before all the rest.
	rankSources = iota + 1
	rankDiscussion
	rankReviewFeedback
	rankDescription
	// rankHandoffPatches is the reviewer's current CI patches (#541): cut after the description, whose
	// patches they replace, and before the design.
	rankHandoffPatches
	rankDesign
	rankPreviousReview
	rankRefined
	rankSplit
	rankOriginal
	rankTicketBody
)

// noLimit is the limit of a section with none of its own: only fit lowers it.
const noLimit = math.MaxInt

// section is one part of an agent's task. A fixed section (rank 0) is text that is never cut. A
// clipped section renders as head + clip(body, limit) + tail, and a thread section as head + the
// entries that fitThread keeps within total + tail, or as nothing when it keeps none.
type section struct {
	// name is the part as the failure advice and the cut note show it ("the answer").
	name string
	// shorten tells a person how to shorten the part ("edit your answer comment"). It is empty when
	// no person can: the engine wrote the part.
	shorten string
	// text is the whole of a fixed section.
	text string
	// rank is the cut rank of a clipped or thread section (rankDiscussion…), 0 for a fixed one.
	rank int
	// head and tail frame the body or the entries; they are never cut.
	head, tail string
	// body is a clipped section's text, cut to limit; wrap, when set, frames the cut body (a fence).
	body string
	wrap func(string) string
	// entries are a thread's entries, oldest first, each cut to perEntry; limit is their total.
	entries  []string
	perEntry int
	// caps, when set, is a cut for each entry, in place of perEntry (the review feedback's).
	caps   []int
	thread bool
	limit  int
	// cut and out record what fit did: the part was shortened, or left out whole.
	cut, out bool
	// rewrite marks a part the agent rewrites as a whole (the refiner's refined version, the
	// architect's refined ticket, design and split): its cut note asks it to read the whole text
	// first and keep what it was not shown (#466, FR-8).
	rewrite bool
	// foreign marks a part whose text comes from another repository (#840): the engine downloads none of
	// the attachments it links.
	foreign bool
}

// rewritten is s marked as a part the agent rewrites (rewrite).
func (s section) rewritten() section {
	s.rewrite = true
	return s
}

// capOf is the cut of the thread's entry i.
func (s section) capOf(i int) int {
	if i < len(s.caps) {
		return s.caps[i]
	}
	return s.perEntry
}

// keptEntries are the thread's entries that fit at its current limit, and the note on what it cut.
func (s section) keptEntries() (kept []string, note string) {
	return fitThreadCaps(s.entries, s.capOf, s.limit)
}

// lost reports whether the section shows less than its whole text at its current limit: a body over
// its limit, a thread that left out or cut an entry, a part left out (#466, FR-4).
func (s section) lost() bool {
	switch {
	case s.rank == 0:
		return false
	case s.out:
		return true
	case s.thread:
		_, note := s.keptEntries()
		return note != ""
	}
	return len(s.body) > s.limit
}

// whole is the section's whole text, as its full-text file holds it: the body, or every entry of the
// thread whole, joined as the thread joins them.
func (s section) whole() string {
	if s.thread {
		return strings.Join(s.entries, "\n\n")
	}
	return s.body
}

// fileName is the name of the section's full-text file: the part and a hash of its whole text, so the
// same part with the same text maps to the same file in every call of a run (A-6, EC-5).
func (s section) fileName() string {
	sum := sha256.Sum256([]byte(s.whole()))
	return slug(s.name) + "-" + hex.EncodeToString(sum[:])[:12] + ".md"
}

// slug is name in lower-case letters, digits and single hyphens, 60 bytes at most: safe in a file name.
func slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if b.Len() == 60 {
			break
		}
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

// whereWhole is what a cut or left-out note adds when the section's whole text is in a file of the
// directory dir: its path and size, how to read it, and for a part the agent rewrites, to read it first
// and keep what it was not shown (FR-5, FR-8). Empty without a directory.
func (s section) whereWhole(dir string) string {
	if dir == "" {
		return ""
	}
	more := fmt.Sprintf(" Its whole text, %d bytes, is in `%s`: read it with `Read`, in pieces with `offset` and `limit` (in lines) when one read does not return it whole.",
		len(s.whole()), filepath.Join(dir, s.fileName()))
	if s.rewrite {
		more += " Read this file before you rewrite the part, and keep the sections you were not shown as they are, unless the discussion asks to change them."
	}
	return more
}

// fixed is a section that is never cut.
func fixed(name, shorten, text string) section {
	return section{name: name, shorten: shorten, text: text}
}

// clipped is a section whose body is cut to limit bytes, and further by fit at its rank.
func clipped(name string, rank int, head, body string, limit int, tail string) section {
	return section{name: name, rank: rank, head: head, body: body, limit: limit, tail: tail}
}

// threadOf is a section of entries, oldest first, each cut to perEntry, the newest kept within total;
// fit lowers total at its rank, so the oldest entries go first.
func threadOf(name string, rank int, head string, entries []string, perEntry, total int, tail string) section {
	return section{name: name, rank: rank, head: head, entries: entries, perEntry: perEntry, limit: total, tail: tail, thread: true}
}

// render writes the section at its current limit. dir is the directory of the run's full texts: a
// note on a cut or left-out part names the part's file there; empty names none.
func (s section) render(dir string) string {
	switch {
	case s.rank == 0:
		return s.text
	case s.out:
		return s.head + fmt.Sprintf("_(Left out to fit the task: %s.%s)_\n", s.name, s.whereWhole(dir)) + s.tail
	case s.thread:
		kept, note := s.keptEntries()
		if len(kept) == 0 {
			return ""
		}
		if note != "" && dir != "" {
			note = strings.TrimSuffix(note, "._\n\n") + "." + s.whereWhole(dir) + "_\n\n"
		}
		return s.head + note + strings.Join(kept, "\n\n") + s.tail
	}
	body := clipWith(s.body, s.limit, s.whereWhole(dir))
	if s.wrap != nil {
		body = s.wrap(body)
	}
	return s.head + body + s.tail
}

// content is how many bytes of its body or entries the section holds at its current limit: what fit
// can still cut.
func (s section) content() int {
	switch {
	case s.rank == 0 || s.out:
		return 0
	case s.thread:
		kept, _ := s.keptEntries()
		n := 0
		for _, e := range kept {
			n += len(e)
		}
		return n
	}
	return min(len(s.body), s.limit)
}

// lower shortens the section by at least excess bytes of content, and leaves it out once none is left.
func (s *section) lower(excess int) {
	s.limit = s.content() - excess
	s.cut = true
	if s.limit <= 0 || s.content() == 0 { // a thread whose newest entry no longer fits keeps none
		s.out = true
	}
}

// task is an agent's task: its sections, in order. Service.runAgent fits it to taskLimit (fit).
type task []section

// fixedTask wraps one string the engine wrote as a task of one fixed section, which no person can
// shorten: a follow-up such as a failed check's output.
func fixedTask(name, text string) task {
	return task{fixed(name, "", text)}
}

// and returns t with the sections after it, leaving t as it is.
func (t task) and(s ...section) task {
	out := make(task, 0, len(t)+len(s))
	return append(append(out, t...), s...)
}

// String renders every section at its own limit: the task as built, uncut.
func (t task) String() string {
	return t.render("")
}

// render renders every section at its current limit, naming the full-text files of dir in its notes.
func (t task) render(dir string) string {
	var b strings.Builder
	for _, s := range t {
		b.WriteString(s.render(dir))
	}
	return b.String()
}

// fullText is the whole text of a part that a task shows cut or left out, and the name of its file in
// the run's full-text directory (#466).
type fullText struct {
	part, name, text string
}

// textDirer gives the directory of a run's full texts, made on first use (runTexts).
type textDirer interface {
	dir() (string, error)
}

// fitted is a task fitted to its limit: its text, whether fit cut a part, and the whole texts of the
// parts it shows cut or left out, to write before the agent starts; files are their files once fitIn
// has written them.
type fitted struct {
	text  string
	cut   bool
	texts []fullText
	files []agent.TextFile
}

// fit renders the task within limit bytes, naming no full-text file: fitWith without a directory.
func (t task) fit(limit int) (text string, cut bool, err error) {
	f, err := t.fitWith(limit, nil)
	return f.text, f.cut, err
}

// fitWith renders the task within limit bytes. cut says whether a part was shortened to fit: the parts
// that may be are shortened in the order of their rank (A-1), each down to nothing before the next,
// and a note at the top of the task says which were cut or left out. A task still over limit once
// every such part is left out is a *taskTooLargeError, naming its largest fixed section: it is not
// run, and no full text is to be written (EC-2).
//
// With texts set, the note of each part cut or left out, by fit or by a limit of its own, names the
// file of texts' directory that holds its whole text, and the result lists those texts (FR-4, FR-5);
// a task that loses nothing asks for no directory (EC-1). A directory that cannot be made is a
// *textWriteError.
func (t task) fitWith(limit int, texts textDirer) (fitted, error) {
	size := len(t.String())
	t = t.and() // a copy: fit lowers the limits of its sections
	dir := ""
	for {
		if dir == "" && texts != nil && slices.ContainsFunc(t, section.lost) {
			d, err := texts.dir()
			if err != nil {
				return fitted{}, &textWriteError{part: t[slices.IndexFunc(t, section.lost)].name, err: err}
			}
			dir = d
		}
		text := t.cutNote(limit) + t.render(dir)
		excess := len(text) - limit
		if excess <= 0 {
			f := fitted{text: text, cut: slices.ContainsFunc(t, func(s section) bool { return s.cut })}
			if dir != "" {
				for _, s := range t {
					if s.lost() {
						f.texts = append(f.texts, fullText{part: s.name, name: s.fileName(), text: s.whole()})
					}
				}
			}
			return f, nil
		}
		i := t.nextCut()
		if i < 0 {
			largest := t.largestFixed()
			return fitted{}, &taskTooLargeError{part: largest.name, shorten: largest.shorten, size: size, limit: limit}
		}
		t[i].lower(excess)
	}
}

// textWriteError is a full text of a cut part the engine could not write: the agent does not start,
// since it could not read what its task names (A-4, EC-4). It matches agent.ErrCannotStart.
type textWriteError struct {
	part string
	err  error
}

func (e *textWriteError) Error() string {
	return fmt.Sprintf("the engine could not write the full text of %s: %v", e.part, e.err)
}

func (e *textWriteError) Unwrap() error { return e.err }

func (e *textWriteError) Is(target error) bool { return target == agent.ErrCannotStart }

// textReadError is a full text a call relies on that cannot be read before the call, by the engine or
// inside the job's sandbox (#548, FR-5, A-6): the agent does not start. It matches agent.ErrCannotStart.
type textReadError struct {
	part, path string
	err        error
}

func (e *textReadError) Error() string {
	return fmt.Sprintf("the engine could not read the full text of %s at %s: %v", e.part, e.path, e.err)
}

func (e *textReadError) Unwrap() error { return e.err }

func (e *textReadError) Is(target error) bool { return target == agent.ErrCannotStart }

// nextCut is the index of the section fit shortens next: the first of the lowest rank that still
// holds content, -1 when none does.
func (t task) nextCut() int {
	next := -1
	for i, s := range t {
		if s.rank == 0 || s.content() == 0 {
			continue
		}
		if next < 0 || s.rank < t[next].rank {
			next = i
		}
	}
	return next
}

// largestFixed is the largest section fit cannot cut.
func (t task) largestFixed() section {
	largest := section{}
	for _, s := range t {
		if s.rank == 0 && len(s.text) > len(largest.text) {
			largest = s
		}
	}
	return largest
}

// cutNote is the note at the top of a cut task: the parts that were cut and those left out (FR-4).
// It is empty when nothing was.
func (t task) cutNote(limit int) string {
	var cut, out []string
	for _, s := range t {
		switch {
		case s.out:
			out = append(out, s.name)
		case s.cut:
			cut = append(cut, s.name)
		}
	}
	if len(cut) == 0 && len(out) == 0 {
		return ""
	}
	var parts []string
	if len(cut) > 0 {
		parts = append(parts, "cut: "+strings.Join(cut, ", "))
	}
	if len(out) > 0 {
		parts = append(parts, "left out: "+strings.Join(out, ", "))
	}
	return fmt.Sprintf("_Note: this task was shortened to fit the limit of %d bytes (%s)._\n\n", limit, strings.Join(parts, "; "))
}

// taskTooLargeError is a task over the limit once every part that can be cut is: the agent cannot
// start with it, and a retry fails the same way until part is shortened (it matches
// agent.ErrCannotStart).
type taskTooLargeError struct {
	part, shorten string
	size, limit   int
}

func (e *taskTooLargeError) Error() string {
	return fmt.Sprintf("the task is too large: %d bytes, over the limit of %d, and its largest part, %s, cannot be cut", e.size, e.limit, e.part)
}

func (e *taskTooLargeError) Is(target error) bool { return target == agent.ErrCannotStart }

// The parts of a task, as the failure advice and the cut note name them.
const (
	// The parts of the task of `/ai ask`, on a ticket, a pull request or a line.
	questionPart         = "your question"
	questionShorten      = "shorten your question"
	earlierCommentsPart  = "the earlier comments"
	linkedTicketBodyPart = "the linked ticket's description"
	linkedDiscussionPart = "the discussion of the linked ticket"
	commentedLinePart    = "the commented line and its diff hunk"
	lineThreadPart       = "the earlier comments of the line's thread"
	// followUpPart is what the engine tells the agent after an attempt: a failed check, a missing
	// report line, the files still in conflict.
	followUpPart = "the engine's follow-up"
	// ciKeptPart is the note on the CI changes the engine took out of the working tree.
	ciKeptPart = "the note on the kept CI changes"
	// limitsPart is the call's turn limit and time, which runAgent adds at the end of every task.
	limitsPart = "the limits of this run"
	// attachmentsPart is the list of the attachments the engine downloaded, which runAgent adds before it.
	attachmentsPart = "the attachments"
	// The parts of the implementer's round.
	instructionsPart   = "the instructions"
	ticketBodyPart     = "the ticket's description"
	discussionPart     = "the discussion"
	answerPart         = "the answer to the agent's question"
	answerShorten      = "edit your answer to the agent's question"
	decisionsPart      = "the binding decisions"
	designPart         = "the technical design"
	reviewFeedbackPart = "the review feedback"
	descriptionPart    = "the description of the pull request"
	mergePart          = "the merge section"
	// ciFailurePart is the failed CI jobs of the commit a round works on or reviews (#517).
	ciFailurePart = "the CI failure"
	// ciFixAimPart is the aim of the automatic CI fix round (#557).
	ciFixAimPart = "the aim of the CI fix round"
	// The parts of the other state agents' tasks.
	refinedPart      = "the refined ticket"
	splitPart        = "the split"
	originalPart     = "the original request"
	verdictPart      = "the design verdict"
	verdictShorten   = "shorten the design verdict in the ticket's description"
	reportPart       = "the report format"
	checksPart       = "the checks report"
	findingsPart     = "the challenge's findings"
	wholeFeaturePart = "the note on the whole feature"
	optInPart        = "the opt-in test suites"
	// ciHandoffsPart is the reviewer's index of the pull request's CI handoffs, ciPatchesPart their
	// current patches (#541).
	ciHandoffsPart = "the CI handoffs"
	ciPatchesPart  = "the current CI patches"
	// previousReviewPart is the previous review in a later review round.
	previousReviewPart = "the previous review"
)

// answerSection is the answer to the agent's last question, a fixed section a person shortens by
// editing it; nothing when there is no answer.
func answerSection(answer *forge.Comment) task {
	if answer == nil {
		return nil
	}
	return task{fixed(answerPart, answerShorten, fmt.Sprintf("\n## Answer to your question, from @%s\n\n%s\n", answer.Author, answer.Body))}
}
