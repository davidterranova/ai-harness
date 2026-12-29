package dispatch

import (
	"context"
	"errors"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// FR-3, NFR-2, NFR-5, AC-4 to AC-7 of #688: what an approval covers. The walk of the commits is
// gitops.Repo.OnlyMergesBase, tested on real repositories there; here, onlyMerges is its answer.
func TestApprovalCovers(t *testing.T) {
	approve := func(sha string) string {
		return reviewCountBody(4, reviewEvent{Kind: reviewEventApprove, Head: sha})
	}
	changes := reviewCountBody(4, reviewEvent{Kind: reviewEventChanges, Round: 1, Cap: 3})
	restart := reviewCountBody(4, reviewEvent{Kind: reviewEventRestart, Author: "dev", Source: sourceComment, ID: 7})
	applied := headRecordLine(4, shaB, headByApplyCI)
	bot := func(bodies ...string) func(*rowEnv) {
		return func(e *rowEnv) {
			for _, b := range bodies {
				e.comment(b)
			}
		}
	}
	tests := map[string]struct {
		build      func(e *rowEnv)
		head       string
		onlyMerges bool
		err        error
		want       bool
		// own are the commits given to the walk; walked tells whether it was asked at all.
		own    string
		walked bool
	}{
		"the approved commit":                       {build: bot(approve(shaA)), head: shaA, want: true},
		"the approved commit, in upper case":        {build: bot(approve(shaA)), head: strings.ToUpper(shaA), want: true},
		"AC-5 clean merges on top":                  {build: bot(approve(shaA)), head: shaD, onlyMerges: true, want: true, walked: true},
		"AC-4 an applied handoff on top":            {build: bot(approve(shaA), applied), head: shaB, onlyMerges: true, want: true, own: shaB, walked: true},
		"AC-6 another commit on top":                {build: bot(approve(shaA), applied), head: shaD, own: shaB, walked: true},
		"a record of another kind is not passed on": {build: bot(approve(shaA), headRecordLine(4, shaB, headByImplementer)), head: shaB, walked: true},
		"a record of another ticket":                {build: bot(approve(shaA), headRecordLine(5, shaB, headByApplyCI)), head: shaB, walked: true},
		"NFR-2 a record in a person's text": {build: func(e *rowEnv) {
			e.comment(approve(shaA))
			e.mem.AddComment(4, "dev", applied)
		}, head: shaB, walked: true},
		"NFR-2 a record in an agent's text": {build: bot(approve(shaA), "✅ report\n"+neutralise(applied)), head: shaB, walked: true},
		"NFR-2 an approval by a person":     {build: func(e *rowEnv) { e.mem.AddComment(4, "dev", approve(shaA)) }, head: shaA},
		"AC-7 an approval without a commit": {build: bot(approve("")), head: shaA},
		"AC-7 it hides an older approval":   {build: bot(approve(shaA), approve("")), head: shaA},
		"no verdict":                        {build: func(*rowEnv) {}, head: shaA},
		"a later request for changes":       {build: bot(approve(shaA), changes), head: shaA},
		"a later restart of the count":      {build: bot(approve(shaA), restart), head: shaA},
		"a new approval after changes":      {build: bot(approve(shaB), changes, approve(shaA)), head: shaA, want: true},
		"the history cannot be read":        {build: bot(approve(shaA)), head: shaD, onlyMerges: true, err: errors.New("fetch: refused"), walked: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newRowEnv(t)
			tt.build(e)
			e.copy.onlyMerges, e.copy.mergesErr = tt.onlyMerges, tt.err
			lazy := &lazyCopy{open: e.copy.open}
			defer lazy.done()
			pr := e.mem.Pulls[0]
			got, err := e.svc.approvalCovers(context.Background(), 4, listComments(t, e.mem, 4), pr, tt.head, lazy)
			if want := tt.want && tt.err == nil; got != want || !errors.Is(err, tt.err) {
				t.Errorf("approvalCovers = %t, %v; want %t, %v", got, err, want, tt.err)
			}
			if !tt.walked {
				if e.copy.opened != 0 {
					t.Error("a working copy was opened")
				}
				return
			}
			want := strings.TrimSpace(strings.Join([]string{pr.Head, "main", shaA, tt.head, tt.own}, " "))
			if len(e.copy.checked) != 1 || e.copy.checked[0] != want {
				t.Errorf("walked %q, want %q", e.copy.checked, want)
			}
		})
	}
}

// Out of scope of #694: to the automatic round, a head `/ai apply-ci` made stays one the engine did not push.
func TestCIFixHistoryIgnoresApplyCI(t *testing.T) {
	h := readCIFixHistory([]forge.Comment{
		{ID: 1, Author: "ai-bot", Body: headRecordLine(4, shaA, headByImplementer)},
		{ID: 2, Author: "ai-bot", Body: headRecordLine(4, shaB, headByApplyCI)},
	}, "ai-bot", 4)
	if last, ok := h.lastPush(shaB); !ok || last.sha != shaA || len(h.pushes) != 1 {
		t.Errorf("last push = %+v, %t, pushes %+v; want the implementer's alone", last, ok, h.pushes)
	}
}
