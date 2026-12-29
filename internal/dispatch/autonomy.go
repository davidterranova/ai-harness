package dispatch

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// autonomyMarker is on the bot's comment that records a ticket's involvement level: the level, the
// command comment that asked for it, and the issue that comment is on (ticketAutonomy checks it). A
// part of a split gets its parent's record, which names the parent's command.
var autonomyMarker = regexp.MustCompile(`<!-- ai-harness:autonomy level=([a-z]+) cmd=(\d+) on=(\d+) -->`)

// autonomyVerbs are the commands that take `--autonomy` (FR-4 of #430).
var autonomyVerbs = map[string]bool{workflow.VerbRefine: true, "approve": true, workflow.VerbStart: true}

// errAutonomyVerbs declines `--autonomy` on any other command (FR-19 of #430).
var errAutonomyVerbs = errors.New("only `/ai refine`, `/ai approve` and `/ai start` take `--autonomy`: it sets the ticket's involvement level")

// maxAutonomyDepth bounds the walk from a part up to the ticket whose command its record names.
const maxAutonomyDepth = 5

// autonomyFlagIn tells whether the flags at the start of a command's arguments hold an `--autonomy`,
// for the commands that do not take it.
func autonomyFlagIn(args string) bool {
	_, ok := flagsIn(args)["autonomy"]
	return ok
}

// autonomyRecord is an involvement level record the bot wrote on a ticket.
type autonomyRecord struct {
	level   project.Autonomy
	cmd, on int64
}

func (r autonomyRecord) marker() string {
	return fmt.Sprintf("<!-- ai-harness:autonomy level=%s cmd=%d on=%d -->", r.level, r.cmd, r.on)
}

// autonomyRecords are the level records of the bot's comments, oldest first. Nothing else is read:
// not the description, not a person's comment (NFR-1 of #430).
func (s *Service) autonomyRecords(comments []forge.Comment) []autonomyRecord {
	var out []autonomyRecord
	for _, c := range comments {
		if c.Author != s.Bot {
			continue
		}
		for _, m := range autonomyMarker.FindAllStringSubmatch(c.Body, -1) {
			r := autonomyRecord{level: project.Autonomy(m[1])}
			r.cmd, _ = strconv.ParseInt(m[2], 10, 64)
			r.on, _ = strconv.ParseInt(m[3], 10, 64)
			out = append(out, r)
		}
	}
	return out
}

// repoLevel is the repository's involvement level.
func (s *Service) repoLevel() project.Autonomy {
	if s.States == nil {
		return project.AutonomyStandard
	}
	return s.States.Project.Level()
}

// ticketAutonomy is a ticket's involvement level (FR-6 of #430): of the records the bot wrote on it
// whose command a person asked for, the one whose command is newest, else the repository's
// autonomy. The command orders them, not the record's comment: a bot comment that repeats an older
// record (an agent's report copying it) then only restates a command a later one overrides (NFR-1).
// A part's inherited record names its parent's command, older than any command on the part. comments are the ticket's;
// nil reads them. A record counts only when (FR-5, NFR-1):
//   - its level is a level;
//   - it is on the ticket, or on a part of the ticket it names (FR-7): on is the ticket or one of the
//     tickets above it;
//   - the command it names, on that ticket, is `/ai refine`, `/ai approve` or `/ai start` with the
//     same `--autonomy`, by a person who may command agents (askedFor).
//
// A record it ignores is logged with the issue and the command it names.
func (s *Service) ticketAutonomy(ctx context.Context, ticket int64, comments []forge.Comment) (nextactions.Autonomy, error) {
	if comments == nil {
		var err error
		if comments, err = s.T.ListComments(ctx, ticket); err != nil {
			return nextactions.Autonomy{}, fmt.Errorf("list comments of #%d: %w", ticket, err)
		}
	}
	records := byNewestCommand(s.autonomyRecords(comments))
	var above []int64 // the tickets above this one, read once
	for _, r := range records {
		ok, verb, err := s.acceptedAutonomy(ctx, ticket, comments, r, &above)
		if err != nil {
			return nextactions.Autonomy{}, err
		}
		if !ok {
			s.Log.Warn("ignoring an involvement level no person asked for", "issue", ticket, "level", string(r.level), "command", r.cmd, "on", r.on)
			continue
		}
		return nextactions.Autonomy{Level: string(r.level), Command: r.cmd, On: r.on, Verb: verb}, nil
	}
	return nextactions.Autonomy{Level: string(s.repoLevel())}, nil
}

// byNewestCommand orders level records by the command they name, newest first (comment IDs grow
// with time), each record once: a repeated one is checked, and logged, once.
func byNewestCommand(records []autonomyRecord) []autonomyRecord {
	seen := map[autonomyRecord]bool{}
	out := make([]autonomyRecord, 0, len(records))
	for i := len(records) - 1; i >= 0; i-- {
		if r := records[i]; !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].cmd > out[j].cmd })
	return out
}

// acceptedAutonomy tells whether a level record counts (see ticketAutonomy), and the verb of its
// command. above caches the tickets above the ticket, nil until read.
func (s *Service) acceptedAutonomy(ctx context.Context, ticket int64, comments []forge.Comment, r autonomyRecord, above *[]int64) (bool, string, error) {
	if _, err := project.ParseAutonomy(string(r.level)); err != nil {
		return false, "", nil
	}
	if r.on != ticket {
		if *above == nil {
			var err error
			if *above, err = s.ticketsAbove(ctx, ticket); err != nil {
				return false, "", err
			}
		}
		found := false
		for _, n := range *above {
			found = found || n == r.on
		}
		if !found {
			return false, "", nil
		}
	}
	var verb string
	ok, err := s.askedFor(ctx, ticket, comments, r.on, r.cmd, func(v string, o Override) bool {
		verb = v
		return autonomyVerbs[v] && o.Autonomy == r.level
	})
	return ok, verb, err
}

// ticketsAbove are the tickets a ticket is a part of, nearest first, up to maxAutonomyDepth. It is
// never nil, so that a ticket with none is read once.
func (s *Service) ticketsAbove(ctx context.Context, ticket int64) ([]int64, error) {
	out := []int64{}
	n := ticket
	for range maxAutonomyDepth {
		parent, err := s.T.PartOf(ctx, n)
		if errors.Is(err, forge.ErrNotFound) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("the ticket #%d is a part of: %w", n, err)
		}
		out = append(out, parent)
		n = parent
	}
	return out, nil
}

// TicketAutonomy is a ticket's involvement level and where it comes from, as the engine resolves it
// (ticketAutonomy): the next-actions block names it (FR-18 of #430). It also tells whether the engine
// merges the ticket's pull request (engineMerges); when that cannot be read, which is logged, a person
// does.
func (s *Service) TicketAutonomy(ctx context.Context, ticket int64) (nextactions.Autonomy, error) {
	level, err := s.ticketAutonomy(ctx, ticket, nil)
	if err != nil {
		return level, err
	}
	if level.EngineMerges, err = s.engineMerges(ctx, ticket, level); err != nil {
		s.Log.Warn("cannot tell whether the engine merges the pull request: the texts say that a person does", "issue", ticket, "error", err)
	}
	return level, nil
}

// ticketPolicy is the question policy of the agents of a ticket, from its level (FR-8 of #430).
func (s *Service) ticketPolicy(ctx context.Context, ticket int64, comments []forge.Comment) (project.Policy, error) {
	if s.States == nil {
		return project.Policy{}, nil
	}
	level, err := s.ticketAutonomy(ctx, ticket, comments)
	if err != nil {
		return project.Policy{}, err
	}
	return s.States.Project.PolicyAt(project.Autonomy(level.Level)), nil
}

// repoPolicy is the question policy at the repository's level, for an agent that works on no ticket.
func (s *Service) repoPolicy() project.Policy {
	if s.States == nil {
		return project.Policy{}
	}
	return s.States.Project.PolicyAt(s.repoLevel())
}

// setAutonomy records the level of a command's `--autonomy` on the ticket it is on, before the
// command acts. On a pull request it refuses the command, since a level is a ticket's: refused is
// then true, and nothing was done.
func (s *Service) setAutonomy(ctx context.Context, number int64, cmd Command) (refused bool, err error) {
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return false, fmt.Errorf("get issue #%d: %w", number, err)
	}
	if is.IsPull {
		s.Log.Info("involvement level refused", "issue", number, "verb", cmd.Verb, "author", cmd.Author, "reason", "pull request")
		return true, s.refuse(ctx, number, cmd, "`--autonomy` sets a ticket's involvement level: post the command on the ticket, not on a pull request. Nothing was done.")
	}
	return false, s.recordAutonomy(ctx, number, cmd)
}

// recordAutonomy records the level a command's `--autonomy` sets on the ticket, before the command
// acts: the label change it makes starts a dispatch of its own, which reads the level. A second run
// of the same command posts nothing new.
func (s *Service) recordAutonomy(ctx context.Context, ticket int64, cmd Command) error {
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	for _, r := range s.autonomyRecords(comments) {
		if r.cmd == cmd.CommentID && r.on == ticket {
			return nil
		}
	}
	r := autonomyRecord{level: cmd.Override.Autonomy, cmd: cmd.CommentID, on: ticket}
	body := fmt.Sprintf("🎚️ The involvement level of this ticket is now `%s`, as @%s asked with `/ai %s --autonomy %s`. %s\n\n%s",
		r.level, cmd.Author, cmd.Verb, r.level, levelMeaning(r.level), r.marker())
	if _, err := s.T.Comment(ctx, ticket, body); err != nil {
		return fmt.Errorf("record the involvement level of #%d: %w", ticket, err)
	}
	s.Log.Info("involvement level set by a command", "issue", ticket, "level", string(r.level), "command", cmd.CommentID, "author", cmd.Author)
	return nil
}

// levelMeaning says what a level does to the agents' questions.
func levelMeaning(l project.Autonomy) string {
	switch l {
	case project.AutonomyGuided:
		return "The refiner, the architect and the implementer ask about every open point."
	case project.AutonomyAuto:
		return "The refiner, the architect and the implementer decide open points on their own and record them."
	}
	return "The refiner, the architect and the implementer follow the repository's `questions` settings."
}

// inheritAutonomy gives a part of a split its parent's level at creation (FR-7 of #430): the
// parent's record, which names the parent's command, so the part's check holds. A parent whose level
// is the repository's gives none: its parts read the repository's level too.
func (s *Service) inheritAutonomy(ctx context.Context, part int64, level nextactions.Autonomy) {
	if level.Command == 0 {
		return
	}
	r := autonomyRecord{level: project.Autonomy(level.Level), cmd: level.Command, on: level.On}
	body := fmt.Sprintf("🎚️ The involvement level of this part is `%s`, the level of the ticket it was split from (#%d).\n\n%s", r.level, r.on, r.marker())
	if _, err := s.T.Comment(ctx, part, body); err != nil {
		// The part then has the repository's level; the next-actions block shows it.
		s.Log.Error("cannot give a part its parent's involvement level", "issue", part, "level", level.Level, "error", err)
	}
}

// autonomyHelp words the levels for the flags' help.
func autonomyHelp() string {
	names := make([]string, len(project.Autonomies))
	for i, l := range project.Autonomies {
		names[i] = string(l)
	}
	return strings.Join(names, "`, `")
}
