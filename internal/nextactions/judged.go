package nextactions

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// What the logs of a failed CI said (#823), kept in a hidden line of the block of a ticket's description, so that
// a settled result is not read again (TD-9 of #810). Like the line of a hold, it is never in a comment or a pull
// request. The dispatch package reads the logs and compares the results.

// CIJudgement is what the logs of the failed runs of a head said, by run.
type CIJudgement struct {
	Head string
	Runs map[int64]JudgedRun
}

// JudgedRun is one result of a run: when its last job ended, in Unix seconds (0 when none has an end), and
// whether every failed job of it lost its runner or its Docker daemon.
type JudgedRun struct {
	End  int64
	Lost bool
}

const (
	judgedLost = "lost"
	judgedCode = "code"
)

var (
	judgedLineRe  = regexp.MustCompile(`<!-- ai-harness:ci-judged head=(\S+) runs=(\S*) -->\n?`)
	judgedEntryRe = regexp.MustCompile(`^(\d+):(\d+):(lost|code)$`)
)

// line is the hidden line of the judgement.
func (j CIJudgement) line() string {
	entries := make([]string, 0, len(j.Runs))
	for _, id := range slices.Sorted(maps.Keys(j.Runs)) {
		word := judgedCode
		if j.Runs[id].Lost {
			word = judgedLost
		}
		entries = append(entries, fmt.Sprintf("%d:%d:%s", id, j.Runs[id].End, word))
	}
	return fmt.Sprintf("<!-- ai-harness:ci-judged head=%s runs=%s -->\n", j.Head, strings.Join(entries, ","))
}

// ReadCIJudgement is the judgement that the block of a description keeps; the zero one, which is of no head, when
// it keeps none. An entry that cannot be read is left out.
func ReadCIJudgement(body string) CIJudgement {
	m := judgedLineRe.FindStringSubmatch(judgedLine(body))
	if m == nil {
		return CIJudgement{}
	}
	j := CIJudgement{Head: m[1], Runs: map[int64]JudgedRun{}}
	for _, text := range strings.Split(m[2], ",") {
		e := judgedEntryRe.FindStringSubmatch(text)
		if e == nil {
			continue
		}
		id, idErr := strconv.ParseInt(e[1], 10, 64)
		end, endErr := strconv.ParseInt(e[2], 10, 64)
		if idErr == nil && endErr == nil {
			j.Runs[id] = JudgedRun{End: end, Lost: e[3] == judgedLost}
		}
	}
	return j
}

// judgedLine is the hidden line of the block that the description body holds now, "" without one.
func judgedLine(body string) string {
	block, _ := Current(body)
	return judgedLineRe.FindString(block)
}

// RecordCIJudgement keeps j in the block of a ticket's description, in place of an older one. It fails when the
// description has no block.
func RecordCIJudgement(ctx context.Context, t forge.Issues, number int64, j CIJudgement) error {
	return editBlock(ctx, t, number, func(block string) string {
		return strings.TrimSuffix(judgedLineRe.ReplaceAllString(block, ""), End) + j.line() + End
	})
}
