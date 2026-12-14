package dispatch

import (
	"context"
	"reflect"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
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
