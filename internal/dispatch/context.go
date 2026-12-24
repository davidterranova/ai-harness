package dispatch

import (
	"fmt"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// How much of a ticket an agent's task holds. The limits are generous: an agent that gets half of a
// comment or of a design takes it for the whole and works from the wrong requirements (cqrs#17,
// where a refiner's six questions were cut after the third). When something is cut anyway, the task
// says so (clip, fitThread).
const (
	// taskLimit is the most bytes an agent's task holds, whatever its parts (NFR-1). 256 000 bytes
	// are about 65 000 to 75 000 tokens, a third of a 200 000-token context window, which leaves the
	// agent room to work: chosen by the maintainer on #309. Service.runAgent fits every task to it, and
	// does not start an agent whose task is over it once every part that can be cut is.
	// The ticket's body, the refined ticket, the design, the split and the pull request description
	// have no limit of their own (noLimit): they are the agents' specification, so fit cuts them only
	// when the whole task is over taskLimit, in rank order (#465).
	taskLimit = 256000
	// originalLimit is how much of the author's original request the planners get.
	originalLimit = 8000
	// commentLimit is how much of one comment a task holds: a batch of questions or a design report
	// fits whole.
	commentLimit = 12000
	// ciLogLimit is how much log output a task's CI section holds, for all its failed jobs together:
	// chosen by the maintainer on #505 (NFR-1, TD-7). Names, links and notes are not counted.
	ciLogLimit = 12000
	// discussionLimit is how much of a ticket's thread a task holds. The oldest comments are left
	// out first.
	discussionLimit = 48000
	// questionContextLimit is how much of what an agent wrote before its question a ❓ comment
	// shows. The question comes first, so the next round's task holds it whole even when this is
	// cut (commentLimit).
	questionContextLimit = 8000
)

// clip cuts s to at most n bytes, like truncate, and says after the cut that the text goes on: the
// agent then knows it does not have all of it.
func clip(s string, n int) string {
	return clipWith(s, n, "")
}

// clipWith is clip with more said at the end of its note, such as where the whole text is (#466).
func clipWith(s string, n int, more string) string {
	if len(s) <= n {
		return s
	}
	return fmt.Sprintf("%s\n\n_(Cut here to fit: the text is %d bytes long and only the first %d are shown.%s)_", truncate(s, n), len(s), n, more)
}

// fitThread keeps the newest entries of a thread that fit in total bytes, each cut to perEntry, in
// their order. note is empty when nothing was left out or cut; otherwise it says what was, for the
// top of the thread.
func fitThread(entries []string, perEntry, total int) (kept []string, note string) {
	return fitThreadCaps(entries, func(int) int { return perEntry }, total)
}

// fitThreadCaps is fitThread with a cut of its own for each entry: capOf(i) bytes for entry i.
func fitThreadCaps(entries []string, capOf func(i int) int, total int) (kept []string, note string) {
	size, cut, i := 0, 0, len(entries)-1
	for ; i >= 0; i-- {
		e := entries[i]
		if perEntry := capOf(i); len(e) > perEntry {
			e = truncate(e, perEntry)
			cut++
		}
		if size+len(e) > total {
			break
		}
		size += len(e)
		kept = append(kept, e)
	}
	slices.Reverse(kept)
	var notes []string
	if omitted := i + 1; omitted > 0 {
		notes = append(notes, fmt.Sprintf("the %s left out", plural(omitted, "oldest comment is", "oldest comments are")))
	}
	if cut > 0 {
		notes = append(notes, fmt.Sprintf("%s cut where it ends with \"…\"", plural(cut, "comment is", "comments are")))
	}
	if len(notes) > 0 {
		note = "_To fit, " + strings.Join(notes, " and ") + "._\n\n"
	}
	return kept, note
}

// discussion is the "Discussion so far" part of a task: the ticket's comments, newest last, without
// the engine's markers, as many as fit. It is empty when there is nothing to show.
func discussion(comments []forge.Comment) string {
	return task{discussionSection(comments)}.String()
}

// discussionSection is the discussion as a thread section, which fit shortens first (A-1).
func discussionSection(comments []forge.Comment) section {
	var entries []string
	for _, c := range comments {
		if isHandedRecord(c.Body) { // the architect's task holds its findings in their own section (#593)
			continue
		}
		body := strings.TrimSpace(runMarker.ReplaceAllString(replyMarker.ReplaceAllString(nextactions.Strip(c.Body), ""), ""))
		body = strings.TrimSpace(strings.ReplaceAll(body, questionMarker, ""))
		if body == "" {
			continue
		}
		entries = append(entries, fmt.Sprintf("**%s**: %s", c.Author, body))
	}
	return threadOf(discussionPart, rankDiscussion, "\n## Discussion so far\n\n", entries, commentLimit, discussionLimit, "\n")
}

// plural writes n with the singular or the plural phrase after it.
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
