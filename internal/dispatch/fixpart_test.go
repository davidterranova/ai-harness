package dispatch

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func TestParseFindings(t *testing.T) {
	tests := []struct {
		name         string
		report       string
		wantBlocking int
		wantPR       int
		wantCode     int
	}{
		{
			name:         "blocking against non-blocking",
			report:       "**issue (blocking):** a bug\n`a.go:1`\n\nfix it\n\n**suggestion (non-blocking):** a nicety\n`a.go:2`\n",
			wantBlocking: 1, wantCode: 1,
		},
		{
			name:         "pull-request tag on a section A anchor",
			report:       "**issue (blocking):** the description misses FR-2\n`[pull-request] PR description`\n\nAdd it.\n",
			wantBlocking: 1, wantPR: 1,
		},
		{
			name:         "affected blocking in section B is code",
			report:       "**issue (blocking, test):** a caller breaks\n`[affected] b.go:9`\n",
			wantBlocking: 1, wantCode: 1,
		},
		{
			name:   "pre-existing never blocks",
			report: "**issue (blocking):** old\n`[pre-existing] c.go:3`\n",
		},
		{
			name:         "mixed review keeps both kinds apart",
			report:       "**issue (blocking):** wrong code\n`a.go:1`\n\n**issue (blocking):** stale description\n`[pull-request] PR description`\n",
			wantBlocking: 2, wantPR: 1, wantCode: 1,
		},
		{
			name:         "a blocking finding without an anchor counts as code",
			report:       "**issue (blocking):** no anchor here\n\nsome text\n",
			wantBlocking: 1, wantCode: 1,
		},
		{
			name:   "free text holds no finding",
			report: "Looks odd, but I cannot say why.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blocking := 0
			for _, f := range parseFindings(tt.report) {
				if f.Blocking {
					blocking++
				}
			}
			pr, code := splitBlocking(tt.report)
			if blocking != tt.wantBlocking || len(pr) != tt.wantPR || len(code) != tt.wantCode {
				t.Errorf("blocking %d, pull-request %d, code %d; want %d, %d, %d", blocking, len(pr), len(code), tt.wantBlocking, tt.wantPR, tt.wantCode)
			}
		})
	}
}

func TestParseFindingsFields(t *testing.T) {
	got := parseFindings("**issue (blocking, test):** FR-1 is not met\n`[pull-request] PR description`\n\nSee TD-2 and FR-1, EC-3.\n")
	if len(got) != 1 {
		t.Fatalf("findings %+v", got)
	}
	f := got[0]
	if f.Label != "issue" || f.Subject != "FR-1 is not met" || f.Anchor != "PR description" || !f.AboutPullRequest() {
		t.Errorf("finding %+v", f)
	}
	if want := []string{"FR-1", "TD-2", "EC-3"}; !reflect.DeepEqual(f.IDs, want) {
		t.Errorf("IDs %v, want %v", f.IDs, want)
	}
	if f.Discussion != "See TD-2 and FR-1, EC-3." {
		t.Errorf("discussion %q", f.Discussion)
	}
}

// TestParseFindingsReadsTheClass: a class tag from the set opens the subject and is taken off it; a
// tag outside the set, two classes, or none leave the subject as written and give no class (FR-2,
// EC-2, NFR-2).
func TestParseFindingsReadsTheClass(t *testing.T) {
	tests := []struct {
		name, head, wantClass, wantSubject string
	}{
		{"a class", "**issue (blocking, test):** [test] no test covers FR-1", "test", "no test covers FR-1"},
		{"an upper-case class", "**issue (blocking):** [CI-Handoff] the patch is stale", "ci-handoff", "the patch is stale"},
		{"no class", "**issue (blocking):** the export drops closed cards", "", "the export drops closed cards"},
		{"a tag outside the set", "**issue (blocking):** [security] the token is logged", "", "[security] the token is logged"},
		{"two classes", "**issue (blocking):** [bug] [test] the export drops closed cards", "", "[bug] [test] the export drops closed cards"},
		{"a tag in the middle", "**issue (blocking):** the [bug] tag is late", "", "the [bug] tag is late"},
		{"a non-blocking finding with a class", "**suggestion (non-blocking):** [design] split it", "design", "split it"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseFindings(tt.head + "\n`a.go:1`\n\nfix it\n")
			if len(got) != 1 || got[0].Class != tt.wantClass || got[0].Subject != tt.wantSubject {
				t.Errorf("findings %+v, want class %q and subject %q", got, tt.wantClass, tt.wantSubject)
			}
		})
	}
}

// TestAReviewBeforeTheClassReadsTheSameFindings: a review written before the class reads the same
// blocking findings, subjects and anchors for the fix part (NFR-1, AC-7).
func TestAReviewBeforeTheClassReadsTheSameFindings(t *testing.T) {
	old := "**A. Changed code**\n" +
		"**issue (blocking, test):** an empty report prints nothing (FR-3)\n`report.go:6`\n\nReturn \"No rows\".\n\n" +
		"**issue (blocking):** the description misses FR-2\n`[pull-request] PR description`\n\nAdd it.\n\n" +
		"**B. Outside the diff**\n" +
		"**issue (non-blocking):** old bug\n`[pre-existing] c.go:3`\n"
	about, code := splitBlocking(old)
	if len(about) != 1 || len(code) != 1 {
		t.Fatalf("pull-request %+v, code %+v", about, code)
	}
	if code[0].Subject != "an empty report prints nothing (FR-3)" || code[0].Anchor != "report.go:6" || code[0].Class != "" {
		t.Errorf("code finding %+v", code[0])
	}
	if about[0].Subject != "the description misses FR-2" || about[0].Class != "" {
		t.Errorf("pull-request finding %+v", about[0])
	}
}

func TestParseFindingsDiscussionStopsAtASectionHeading(t *testing.T) {
	tests := []struct {
		name   string
		report string
	}{
		{"section B after the finding", "**issue (blocking):** a bug\n`a.go:1`\n\nfix it\n\n**B. Outside the diff**\nNone\n"},
		{"undecorated label after the finding", "**issue (blocking):** a bug\n`a.go:1`\n\nfix it\n\n**praise:** nice\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseFindings(tt.report)
			if len(got) != 1 || got[0].Discussion != "fix it" {
				t.Errorf("findings %+v, want one with discussion %q", got, "fix it")
			}
		})
	}
}

func TestAReviewOfOnlyPullRequestFindingsSendsTheTicketToInProgress(t *testing.T) {
	ctx := context.Background()
	text := "**issue (blocking):** the description lacks FR-2\n`[pull-request] PR description`\n\nAdd it.\n\n**praise:** clear tests\n`a_test.go:1`\n\nVERDICT: changes"
	runner := &scriptRunner{replies: []agent.Result{{Text: text}}}
	mem, svc := v7Setup(t, runner, "status/in-review", &fakeWork{})
	splitParent(t, mem, parentBranchOf5)

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}

	if got := status(mem, 5); got != "status/in-progress" {
		t.Errorf("status %s, want status/in-progress", got)
	}
	if parts, err := mem.ListParts(ctx, 5); err != nil || len(parts) != 0 {
		t.Errorf("a fix part was created: %+v, %v", parts, err)
	}
}

// featureV8 is feature@7 plus the engine's In Review → Split move for a fix part.
func featureV8(t *testing.T) workflow.Catalog {
	t.Helper()
	cat, err := workflow.NewCatalog(workflow.Workflow{
		Name: "feature", Version: 8, Board: "Feature", ClosedState: "done", SplitState: "split",
		States: []workflow.State{
			{ID: "refinement", Label: "status/refinement", Column: "Refinement", OnEnter: &workflow.Hook{Agent: "refiner"}},
			{ID: "todo", Label: "status/todo", Column: "Todo"},
			{ID: "in-progress", Label: "status/in-progress", Column: "In Progress", OnEnter: &workflow.Hook{Agent: "implementer"}},
			{ID: "in-review", Label: "status/in-review", Column: "In Review", OnEnter: &workflow.Hook{Agent: "reviewer"}},
			{ID: "split", Label: "status/split", Column: "Split"},
			{ID: "done", Label: "status/done", Column: "Done"},
		},
		Transitions: []workflow.Transition{
			{From: "refinement", To: "todo", By: []string{"human"}},
			{From: "todo", To: "in-progress", By: []string{"human"}},
			{From: "in-progress", To: "in-review", By: []string{"agent:implementer", "human"}},
			{From: "in-review", To: "in-progress", By: []string{"agent:reviewer", "human"}},
			{From: "in-review", To: "done", By: []string{"human", "event:pr_merged"}},
			{From: "in-review", To: "split", By: []string{"event:fix_part_opened"}},
			{From: "refinement", To: "split", By: []string{"event:split_approved"}},
			{From: "split", To: "in-review", By: []string{"event:parts_done"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// v8Setup is #5 on feature@8 in In Review, with the parent branch and its pull request.
func v8Setup(t *testing.T, runner agent.Runner, work Workspace) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := v7Setup(t, runner, "status/in-review", &fakeWork{})
	svc.States.Catalog = featureV8(t)
	svc.States.Work = work
	ctx := context.Background()
	if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: "workflow/feature@8"}); err != nil {
		t.Fatal(err)
	}
	if err := mem.AddIssueLabels(ctx, 5, []string{"workflow/feature@8"}); err != nil {
		t.Fatal(err)
	}
	return mem, svc
}

const fixReview = "**issue (blocking, test):** the export drops closed cards (FR-2)\n`export.go:12`\n\nCovers TD-1 too.\n\n**issue (blocking):** the description lacks FR-3\n`[pull-request] PR description`\n\nAdd it.\n\nVERDICT: changes"

func someComment(mem *forge.Memory, n int64, want string) bool {
	comments, _ := mem.ListComments(context.Background(), n)
	for _, c := range comments {
		if strings.Contains(c.Body, want) {
			return true
		}
	}
	return false
}

// onlyPart returns the one part of #5, failing when there is not exactly one.
func onlyPart(t *testing.T, mem *forge.Memory) forge.Issue {
	t.Helper()
	ps, err := mem.ListParts(context.Background(), 5)
	if err != nil || len(ps) != 1 {
		t.Fatalf("parts %+v, %v; want exactly one", ps, err)
	}
	return ps[0]
}

// pushHook runs a function when the engine pushes, to see what exists by then.
type pushHook struct {
	*fakeWork
	onPush func(branch string)
}

func (p pushHook) Push(ctx context.Context, b string) error {
	p.onPush(b)
	return p.fakeWork.Push(ctx, b)
}

func TestChangesOnTheParentPullRequestOpenAFixPart(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{merge: gitops.MergeResult{Merged: true}}
	partsAtPush := -1
	var mem *forge.Memory
	mem, svc := v8Setup(t, &scriptRunner{replies: []agent.Result{{Text: fixReview}}}, pushHook{work, func(string) {
		ps, _ := mem.ListParts(ctx, 5)
		partsAtPush = len(ps)
	}})
	pr := splitParent(t, mem, parentBranchOf5)

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}

	part := onlyPart(t, mem)
	for _, want := range []string{"Split from #5", "the export drops closed cards", "`export.go:12`", "FR-2", "TD-1", "Review](https://git/pulls/", "`" + parentBranchOf5 + "`", "ai-harness:fix-part #5"} {
		if !strings.Contains(part.Body, want) {
			t.Errorf("the part body misses %q:\n%s", want, part.Body)
		}
	}
	if strings.Contains(part.Body, "description lacks") || strings.Contains(part.Body, "merge-trunk") {
		t.Errorf("the part holds a finding about the pull request, or a merge note:\n%s", part.Body)
	}
	if !strings.Contains(part.Title, "Review round 1 of #5") || !part.HasLabel("workflow/feature@8") || !part.HasLabel("status/in-progress") {
		t.Errorf("part %q labels %v", part.Title, part.Labels)
	}
	if blockers, _ := mem.ListBlockedBy(ctx, 5); !reflect.DeepEqual(blockers.Local(), []int64{part.Number}) {
		t.Errorf("blocked by %v, want the part", blockers)
	}
	if got := status(mem, 5); got != "status/split" {
		t.Errorf("status %s, want status/split", got)
	}
	if is, _ := mem.GetIssue(ctx, 5); is.HasLabel("ai/working") || is.HasLabel("ai/failed") {
		t.Errorf("labels %v", is.Labels)
	}
	if !someComment(mem, 5, fmt.Sprintf("fix part #%d", part.Number)) {
		t.Error("the summary does not link the fix part")
	}
	if len(work.pushed) != 1 || work.pushed[0] != parentBranchOf5 || partsAtPush != 0 {
		t.Errorf("pushed %v with %d parts at the time: the clean merge is pushed before the part exists", work.pushed, partsAtPush)
	}
	if !reflect.DeepEqual(work.merged, []string{"main"}) {
		t.Errorf("merged %v", work.merged)
	}
	reviews, _ := mem.ListReviews(ctx, pr.Number)
	if len(reviews) != 1 || !strings.Contains(reviews[0].Body, "ai-harness:review #5") {
		t.Errorf("reviews %+v", reviews)
	}
}

func TestAConflictingTrunkIsNotMergedAndTheBodySaysSo(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{merge: gitops.MergeResult{Conflicts: []string{"a.go"}}}
	mem, svc := v8Setup(t, &scriptRunner{replies: []agent.Result{{Text: fixReview}}}, work)
	splitParent(t, mem, parentBranchOf5)

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}

	part := onlyPart(t, mem)
	if !strings.Contains(part.Body, mergeTrunkMarker) || !strings.Contains(part.Body, "`a.go`") {
		t.Errorf("the part body does not record the conflict:\n%s", part.Body)
	}
	if len(work.pushed) != 0 || work.discards < 2 {
		t.Errorf("pushed %v, discards %d: the merge is abandoned and nothing is pushed", work.pushed, work.discards)
	}
	if status(mem, 5) != "status/split" {
		t.Errorf("status %s", status(mem, 5))
	}
}

func TestNoFixPartInTheLastRound(t *testing.T) {
	ctx := context.Background()
	mem, svc := v8Setup(t, &scriptRunner{replies: []agent.Result{{Text: fixReview}}}, &fakeWork{})
	splitParent(t, mem, parentBranchOf5)
	countedRounds(mem, 5, 2)

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}

	is, _ := mem.GetIssue(ctx, 5)
	if ps, _ := mem.ListParts(ctx, 5); len(ps) != 0 || status(mem, 5) != "status/in-review" || !is.HasLabel("ai/needs-input") {
		t.Errorf("parts %v, status %s, labels %v", ps, status(mem, 5), is.Labels)
	}
}

func TestChangesWithoutAFixPartKeepToday(t *testing.T) {
	ctx := context.Background()
	prOnly := "**issue (blocking):** the description lacks FR-2\n`[pull-request] PR description`\n\nVERDICT: changes"
	tests := map[string]struct {
		report string
		setup  func(t *testing.T, mem *forge.Memory)
	}{
		"only findings about the pull request": {prOnly, func(t *testing.T, mem *forge.Memory) { splitParent(t, mem, parentBranchOf5) }},
		"a ticket that owns no parent branch": {fixReview, func(t *testing.T, mem *forge.Memory) {
			if _, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/5-x", Base: "main", Title: "t", Body: "Closes #5"}); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mem, svc := v8Setup(t, &scriptRunner{replies: []agent.Result{{Text: tt.report}}}, &fakeWork{})
			tt.setup(t, mem)
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if ps, _ := mem.ListParts(ctx, 5); len(ps) != 0 || status(mem, 5) != "status/in-progress" {
				t.Errorf("parts %v, status %s", ps, status(mem, 5))
			}
		})
	}
}

func TestChangesTheEngineCannotReadOpenAFixPartWithTheReviewText(t *testing.T) {
	ctx := context.Background()
	tests := map[string]struct {
		report string
		want   []string // in the one criterion
	}{
		"a blocking finding in another format": {
			"BLOCKING: the export drops closed cards (FR-2)\n\nVERDICT: changes",
			[]string{"BLOCKING: the export drops closed cards (FR-2)"},
		},
		"an empty findings text": {"VERDICT: changes", []string{"Address the changes requested in the review."}},
		"no blocking label": {
			"**suggestion:** rename it\n`a.go:1`\n\nVERDICT: changes",
			[]string{"**suggestion:** rename it"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mem, svc := v8Setup(t, &scriptRunner{replies: []agent.Result{{Text: tt.report}}}, &fakeWork{merge: gitops.MergeResult{Merged: true}})
			splitParent(t, mem, parentBranchOf5)
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			part := onlyPart(t, mem)
			_, criteria, ok := strings.Cut(part.Body, "## Acceptance criteria\n\n")
			if !ok {
				t.Fatalf("no criteria:\n%s", part.Body)
			}
			criteria, _, _ = strings.Cut(criteria, "\n\n")
			if n := strings.Count(criteria, "\n- ") + 1; n != 1 || !strings.HasPrefix(criteria, "- ") {
				t.Errorf("want exactly one criterion, got:\n%s", criteria)
			}
			for _, want := range append(tt.want, "[Review](https://git/pulls/") {
				if !strings.Contains(criteria, want) {
					t.Errorf("the criterion misses %q:\n%s", want, criteria)
				}
			}
			bare := strings.ReplaceAll(criteria, "Address the changes requested in the review.", "")
			if strings.Contains(bare, "VERDICT") || strings.Contains(bare, "changes requested") {
				t.Errorf("the criterion holds the verdict or the heading:\n%s", criteria)
			}
			if got := status(mem, 5); got != "status/split" {
				t.Errorf("status %s, want status/split", got)
			}
		})
	}
}

func TestUnreadableChangesKeepTodayOutsideAFixPart(t *testing.T) {
	ctx := context.Background()
	const unreadable = "BLOCKING: the export drops closed cards\n\nVERDICT: changes"
	t.Run("feature@7", func(t *testing.T) {
		mem, svc := v7Setup(t, &scriptRunner{replies: []agent.Result{{Text: unreadable}}}, "status/in-review", &fakeWork{})
		splitParent(t, mem, parentBranchOf5)
		if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
			t.Fatalf("RunState = %t, %v", ran, err)
		}
		if ps, _ := mem.ListParts(ctx, 5); len(ps) != 0 || status(mem, 5) != "status/in-progress" {
			t.Errorf("parts %v, status %s", ps, status(mem, 5))
		}
	})
	t.Run("the last round", func(t *testing.T) {
		mem, svc := v8Setup(t, &scriptRunner{replies: []agent.Result{{Text: unreadable}}}, &fakeWork{})
		splitParent(t, mem, parentBranchOf5)
		countedRounds(mem, 5, 2)
		if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
			t.Fatalf("RunState = %t, %v", ran, err)
		}
		is, _ := mem.GetIssue(ctx, 5)
		if ps, _ := mem.ListParts(ctx, 5); len(ps) != 0 || !is.HasLabel("ai/needs-input") {
			t.Errorf("parts %v, labels %v", ps, is.Labels)
		}
	})
}

func TestAMissingParentBranchFailsTheRunAndNamesIt(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{}
	mem, svc := v8Setup(t, runner, &fakeWork{})
	mem.AddComment(5, "ai-bot", "recorded\n\n"+strings.Replace(strings.Replace(parentBranchMarker, "%d", "5", 1), "%s", parentBranchOf5, 1))
	if _, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: parentBranchOf5, Base: "main", Title: "t", Body: "Closes #5"}); err != nil {
		t.Fatal(err)
	}

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}

	is, _ := mem.GetIssue(ctx, 5)
	if status(mem, 5) != "status/in-review" || !is.HasLabel("ai/failed") || !someComment(mem, 5, "`"+parentBranchOf5+"` of #5 is missing") {
		t.Errorf("status %s, labels %v", status(mem, 5), is.Labels)
	}
	if ps, _ := mem.ListParts(ctx, 5); len(ps) != 0 {
		t.Errorf("parts %v", ps)
	}
}

func TestAClosedParentPullRequestGetsNoFixPart(t *testing.T) {
	ctx := context.Background()
	mem, svc := v8Setup(t, &scriptRunner{replies: []agent.Result{{Text: fixReview}}}, &fakeWork{})
	pr := splitParent(t, mem, parentBranchOf5)
	if err := mem.ClosePullRequest(ctx, pr.Number); err != nil {
		t.Fatal(err)
	}

	_, _ = svc.RunState(ctx, 5)

	if ps, _ := mem.ListParts(ctx, 5); len(ps) != 0 || status(mem, 5) != "status/in-review" {
		t.Errorf("parts %v, status %s", ps, status(mem, 5))
	}
}

// blockFails makes AddBlockedBy fail while fail is set.
type blockFails struct {
	*forge.Memory
	fail bool
}

func (b *blockFails) AddBlockedBy(ctx context.Context, number, blocker int64) error {
	if b.fail {
		return errors.New("HTTP 500")
	}
	return b.Memory.AddBlockedBy(ctx, number, blocker)
}

func TestRetryFinishesAFixRoundWithoutAnotherPartOrReview(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: fixReview}}}
	work := &fakeWork{}
	mem, svc := v8Setup(t, runner, work)
	pr := splitParent(t, mem, parentBranchOf5)
	flaky := &blockFails{Memory: mem, fail: true}
	svc.T = flaky

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	is, _ := mem.GetIssue(ctx, 5)
	if status(mem, 5) != "status/in-review" || !is.HasLabel("ai/failed") {
		t.Fatalf("after the failure: status %s, labels %v", status(mem, 5), is.Labels)
	}
	onlyPart(t, mem)

	flaky.fail = false
	command(t, mem, svc, "/ai retry")
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState after the retry = %t, %v", ran, err)
	}

	part := onlyPart(t, mem)
	if blockers, _ := mem.ListBlockedBy(ctx, 5); !reflect.DeepEqual(blockers.Local(), []int64{part.Number}) {
		t.Errorf("blocked by %v", blockers)
	}
	is, _ = mem.GetIssue(ctx, 5)
	if status(mem, 5) != "status/split" || is.HasLabel("ai/failed") {
		t.Errorf("status %s, labels %v", status(mem, 5), is.Labels)
	}
	if reviews, _ := mem.ListReviews(ctx, pr.Number); len(reviews) != 1 || len(runner.tasks) != 1 {
		t.Errorf("reviews %d, reviewer runs %d: a retry spends no review round", len(reviews), len(runner.tasks))
	}
	if !someComment(mem, 5, fmt.Sprintf("fix part #%d", part.Number)) {
		t.Error("no comment links the fix part")
	}
	// A second job that finds the same retry resumes nothing.
	if ran, err := svc.RunState(ctx, 5); err != nil || ran {
		t.Errorf("the same retry resumed twice: %t, %v", ran, err)
	}
}

func TestTheOldestClaimOfAFixRoundWins(t *testing.T) {
	ctx := context.Background()
	mem, svc := v8Setup(t, &scriptRunner{}, &fakeWork{})
	mem.AddComment(5, "ai-bot", "claim\n\n"+fmt.Sprintf(fixRoundFmt, 5, 1, sourceReview, 76))

	won, err := svc.claimFixRound(ctx, 5, 1, sourceReview, 77, fixCommit{})
	if err != nil || won {
		t.Fatalf("claimFixRound = %t, %v; the older claim wins", won, err)
	}
	comments, _ := mem.ListComments(ctx, 5)
	if n := strings.Count(joinBodies(comments), "ai-harness:fix-round"); n != 1 {
		t.Errorf("%d claims remain, want the older one only", n)
	}
}

func joinBodies(cs []forge.Comment) string {
	var b strings.Builder
	for _, c := range cs {
		b.WriteString(c.Body + "\n")
	}
	return b.String()
}

const implementerReport = "COMMIT: fix: close the gaps (#6)\n\nFixed the findings.\n\nRan the tests.\n\nNothing to flag."

// alwaysMarkers keeps reporting conflict markers, as an agent that never resolves them leaves.
type alwaysMarkers struct{ *fakeWork }

func (a alwaysMarkers) WithMarkers([]string) []string { return []string{"a.go"} }

// AC-4, NFR-1: the job that opens the fix part starts its implementer, once, with no command.
func TestRunOpenedStartsTheFixPartsImplementerOnce(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{merge: gitops.MergeResult{Merged: true}, changed: [][]string{{"a.go"}}}
	runner := &scriptRunner{replies: []agent.Result{{Text: fixReview}, {Text: implementerReport}}}
	mem, svc := v8Setup(t, runner, work)
	splitParent(t, mem, parentBranchOf5)

	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	part := onlyPart(t, mem)
	if len(runner.tasks) != 1 {
		t.Fatalf("%d runs before RunOpened, want the reviewer's only", len(runner.tasks))
	}
	if err := svc.RunOpened(ctx); err != nil {
		t.Fatalf("RunOpened: %v", err)
	}
	if len(runner.tasks) != 2 {
		t.Fatalf("%d runs, want the reviewer's and the implementer's", len(runner.tasks))
	}
	// The part's label job, which Gitea may also start, finds the run claimed.
	if ran, err := svc.RunState(ctx, part.Number); err != nil || ran {
		t.Errorf("the second run of the part = %t, %v; want none", ran, err)
	}
	// RunOpened forgets what it started.
	if err := svc.RunOpened(ctx); err != nil || len(runner.tasks) != 2 {
		t.Errorf("RunOpened again: %v, %d runs", err, len(runner.tasks))
	}
}

// AC-7: a conflicting trunk leaves the parent branch alone, and the fix part's first round merges it.
func TestAFixPartsFirstRoundMergesTheTrunkOnAConflict(t *testing.T) {
	ctx := context.Background()
	work := &fakeWork{merge: gitops.MergeResult{Conflicts: []string{"a.go"}}, changed: [][]string{{"a.go"}}}
	runner := &scriptRunner{replies: []agent.Result{{Text: fixReview}, {Text: implementerReport}}}
	mem, svc := v8Setup(t, runner, work)
	splitParent(t, mem, parentBranchOf5)

	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if len(work.pushed) != 0 {
		t.Fatalf("pushed %v: the parent branch changes", work.pushed)
	}
	if err := svc.RunOpened(ctx); err != nil {
		t.Fatalf("RunOpened: %v", err)
	}
	if want := []string{"main", "main"}; !reflect.DeepEqual(work.merged, want) {
		t.Errorf("merged %v, want the trunk twice (the engine's try, then the part's branch)", work.merged)
	}
	task := runner.tasks[len(runner.tasks)-1]
	if !strings.Contains(task, "Merge conflicts") || !strings.Contains(task, "merged `main`") || !strings.Contains(task, "`a.go`") {
		t.Errorf("the implementer's task does not hold the conflict:\n%s", task)
	}
}

// EC-6: conflict markers that remain after the attempts fail the fix part's run.
func TestAFixPartFailsWhenConflictMarkersRemain(t *testing.T) {
	ctx := context.Background()
	fw := &fakeWork{merge: gitops.MergeResult{Conflicts: []string{"a.go"}}, changed: [][]string{{"a.go"}}}
	replies := []agent.Result{{Text: fixReview}}
	for i := 0; i < MaxAttempts; i++ {
		replies = append(replies, agent.Result{Text: implementerReport})
	}
	runner := &scriptRunner{replies: replies}
	mem, svc := v8Setup(t, runner, alwaysMarkers{fw})
	splitParent(t, mem, parentBranchOf5)

	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	part := onlyPart(t, mem)
	if err := svc.RunOpened(ctx); err != nil {
		t.Fatalf("RunOpened: %v", err)
	}
	is, _ := mem.GetIssue(ctx, part.Number)
	comments, _ := mem.ListComments(ctx, part.Number)
	if !is.HasLabel("ai/failed") || !someComment(mem, part.Number, "not resolved") {
		t.Errorf("labels %v: the run did not fail on the markers:\n%s", is.Labels, joinBodies(comments))
	}
}
