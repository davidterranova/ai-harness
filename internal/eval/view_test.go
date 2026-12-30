package eval

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// viewWrites are the methods of dispatch.Forge a View refuses; every other method is a read.
var viewWrites = []string{
	"AddBlockedBy", "AddIssueLabels", "CanPushWorkflows", "CloseIssue", "ClosePullRequest", "Comment",
	"CommitToBranch", "CreateBranch", "CreateIssue", "CreatePart", "CreatePullRequest", "CreateReview",
	"DeleteComment", "DeleteLineComment", "EditComment", "EditIssueBody", "EditLineComment",
	"EditPullRequestBody", "EnsureLabel", "GitCredentials", "MarkPullRequestDraft", "MarkPullRequestReady", "RemoveIssueLabel",
	"ReplyInThread",
}

// viewReads are the methods a View passes to the forge, filtered or not.
var viewReads = []string{
	"ActiveRuns", "BranchContains", "BranchHead", "CanReplyInThread", "CommentsSince", "Commit", "CommitRuns", "DefaultBranch",
	"FileContent", "FindAttachments", "FindPullRequest", "FindClosedPullRequest", "GetIssue", "JobLog", "LabelEvents", "ListBlockedBy", "ListComments",
	"ListIssues", "ListLabels", "ListLineComments", "ListMergedPullRequests", "ListParts",
	"ListPullRequestFiles", "ListPullRequests", "ListReviews", "Login", "PartOf", "Permission",
	"PullRequestMergeState", "ReadAttachment", "Run", "RunJobs", "TagCommitDate", "Tags", "WorkflowFiles",
}

// noForge fails the test on any call: its nil interface panics.
type noForge struct{ dispatch.Forge }

// TestViewClassifiesEveryMethod fails when dispatch.Forge gains a method the view has not classified,
// so a new write cannot slip through.
func TestViewClassifiesEveryMethod(t *testing.T) {
	port := reflect.TypeFor[dispatch.Forge]()
	for i := range port.NumMethod() {
		name := port.Method(i).Name
		if !slices.Contains(viewWrites, name) && !slices.Contains(viewReads, name) {
			t.Errorf("dispatch.Forge.%s is neither a read nor a write of the view: classify it", name)
		}
	}
	for _, name := range append(slices.Clone(viewWrites), viewReads...) {
		if _, ok := port.MethodByName(name); !ok {
			t.Errorf("%s is classified but not a method of dispatch.Forge", name)
		}
	}
}

// AC-4: every write errors with ErrReadOnly, and the forge gets no call.
func TestViewRefusesEveryWrite(t *testing.T) {
	v := reflect.ValueOf(NewView(noForge{}, time.Now()))
	for _, name := range viewWrites {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("%s called the forge: %v", name, r)
				}
			}()
			m := v.MethodByName(name)
			args := make([]reflect.Value, m.Type().NumIn())
			for i := range args {
				args[i] = reflect.Zero(m.Type().In(i))
			}
			args[0] = reflect.ValueOf(context.Background())
			out := m.Call(args)
			err, _ := out[len(out)-1].Interface().(error)
			if !errors.Is(err, ErrReadOnly) {
				t.Errorf("%s: err = %v, want ErrReadOnly", name, err)
			}
		})
	}
}

// history is a forge with a fixed history around a cutoff.
type history struct {
	dispatch.Forge
	at time.Time
}

func (h history) ListComments(context.Context, int64) ([]forge.Comment, error) {
	return []forge.Comment{{ID: 1, CreatedAt: h.at.Add(-time.Minute)}, {ID: 2, CreatedAt: h.at}, {ID: 3, CreatedAt: h.at.Add(time.Minute)}}, nil
}

func (h history) ListReviews(context.Context, int64) ([]forge.Review, error) {
	return []forge.Review{{ID: 1, SubmittedAt: h.at.Add(-time.Hour)}, {ID: 2, SubmittedAt: h.at.Add(time.Hour)}}, nil
}

func (h history) LabelEvents(context.Context, int64) ([]forge.LabelEvent, error) {
	return []forge.LabelEvent{{ID: 1, CreatedAt: h.at.Add(-time.Second)}, {ID: 2, CreatedAt: h.at.Add(time.Second)}}, nil
}

func (h history) ListLineComments(context.Context, int64) ([]forge.LineComment, error) {
	return []forge.LineComment{{ID: 1, CreatedAt: h.at.Add(time.Second)}}, nil
}

func (h history) ListPullRequests(context.Context) ([]forge.PullRequest, error) {
	return []forge.PullRequest{{Number: 10}}, nil
}

func (h history) ListMergedPullRequests(context.Context) ([]forge.PullRequest, error) {
	return []forge.PullRequest{{Number: 7}}, nil
}

func TestViewShowsTheHistoryBeforeTheCutoff(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	v := NewView(history{at: at}, at)
	cs, _ := v.ListComments(ctx, 1)
	rs, _ := v.ListReviews(ctx, 1)
	es, _ := v.LabelEvents(ctx, 1)
	ls, _ := v.ListLineComments(ctx, 1)
	ps, _ := v.ListPullRequests(ctx)
	cases := []struct {
		name string
		got  int
		want int
	}{
		{"comments before the cutoff", len(cs), 1},
		{"reviews before the cutoff", len(rs), 1},
		{"label events before the cutoff", len(es), 1},
		{"line comments before the cutoff", len(ls), 0},
		{"open and merged pull requests", len(ps), 2},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: %d, want %d", c.name, c.got, c.want)
		}
	}
	if cs[0].ID != 1 || rs[0].ID != 1 || es[0].ID != 1 {
		t.Errorf("kept the wrong items: %+v %+v %+v", cs, rs, es)
	}
}
