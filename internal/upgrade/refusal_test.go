package upgrade

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// ignored are the repository's issues labelled harness/ignore.
func ignored(t *testing.T, f *fakeAdmin, open bool) []forge.Issue {
	t.Helper()
	out, err := f.Memory.ListIssues(context.Background(), forge.ListFilter{Open: open, Label: boardsync.IgnoreLabel})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func strandTicket(f *fakeAdmin) { f.AddIssue(7, true, "workflow/feature@2") }

// AC-13, FR-13, FR-16, FR-17: each refusal of the repository's own job leaves one open issue that
// names its cause, however often the job runs, and no run fails.
func TestProposeReportsARefusalInOneIssue(t *testing.T) {
	tests := []struct {
		name   string
		setup  func(f *fakeAdmin)
		models string // the aliases of the target release
		cause  Cause
		want   string // in the issue
	}{
		{"an open ticket on a removed version", strandTicket, "", CauseWorkflowVersion, "homelab/cqrs#7 (workflow/feature@2)"},
		{"an unknown model alias", func(*fakeAdmin) {}, "default: claude-sonnet-5-5", CauseModelAlias, "agents.implementer.model"},
		{"project.yaml does not parse", func(f *fakeAdmin) { f.files[ProjectFile] = "workflows: [" }, "", CauseProjectConfig, ProjectFile},
		{"project.yaml pins a removed version", func(f *fakeAdmin) {
			f.files[ProjectFile] = strings.Replace(customProject, "feature: 3", "feature: 1", 1)
		}, "", CauseProjectConfig, "feature@1 is not in the catalog"},
		{"no Workflows permission", func(f *fakeAdmin) { f.NoWorkflowPush = true }, "", CauseWorkflowsPermission, "Workflows permission"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := onboarded(t, "v0.16.0")
			tt.setup(f)
			o := proposal("v0.17.0")
			if tt.models != "" {
				o.Agents = targetAgents(t, tt.models)
			}
			for i, did := range []string{"opened", "already open"} {
				rep, err := Run(context.Background(), f, catalog(t), o)
				if err != nil {
					t.Fatalf("run %d fails: %v", i+1, err)
				}
				issues := ignored(t, f, true)
				if len(issues) != 1 {
					t.Fatalf("run %d: %d open issues, want 1", i+1, len(issues))
				}
				is := issues[0]
				if !strings.Contains(is.Body, "<!-- ai-harness:upgrade-refused cause="+string(tt.cause)+" -->") || !strings.Contains(is.Body, tt.want) {
					t.Errorf("the issue must name %s and %q:\n%s", tt.cause, tt.want, is.Body)
				}
				if rep.Refused == nil || rep.Refused.Cause != tt.cause || rep.RefusedIssue != is.Number {
					t.Errorf("report = %+v, want %s in #%d", rep, tt.cause, is.Number)
				}
				if d := detailOf(rep, "upgrade"); statusOf(rep, "upgrade") != "blocked" || !strings.Contains(d, did) {
					t.Errorf("run %d: step = %q, want %q", i+1, d, did)
				}
			}
			if len(f.Pulls) != 0 || len(f.commits) != 0 || len(f.deleted) != 0 {
				t.Error("a refused upgrade changes no branch and no pull request")
			}
		})
	}
}

// AC-26, EC-17: a closed issue stays closed, and a new one is opened while the cause remains.
func TestProposeReportsAgainAfterTheIssueIsClosed(t *testing.T) {
	ctx := context.Background()
	f := onboarded(t, "v0.16.0")
	strandTicket(f)
	first, err := Run(ctx, f, catalog(t), proposal("v0.17.0"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.CloseIssue(ctx, first.RefusedIssue); err != nil {
		t.Fatal(err)
	}
	second, err := Run(ctx, f, catalog(t), proposal("v0.17.0"))
	if err != nil {
		t.Fatal(err)
	}
	open, closed := ignored(t, f, true), ignored(t, f, false)
	if len(open) != 1 || open[0].Number != second.RefusedIssue || len(closed) != 1 || closed[0].Number != first.RefusedIssue {
		t.Fatalf("open %+v, closed %+v", open, closed)
	}
}

// NFR-4: the cause outlives a release, so a newer one updates the issue. Issues that are not the
// report of this cause are left alone.
func TestProposeUpdatesTheIssueOfTheCause(t *testing.T) {
	ctx := context.Background()
	f := onboarded(t, "v0.16.0")
	strandTicket(f)
	if err := boardsync.EnsureIgnoreLabel(ctx, f); err != nil {
		t.Fatal(err)
	}
	other, err := f.CreateIssue(ctx, "Digest", CauseModelAlias.marker(), []string{boardsync.IgnoreLabel})
	if err != nil {
		t.Fatal(err)
	}
	quote, err := f.CreateIssue(ctx, "A ticket that quotes the marker", CauseWorkflowVersion.marker(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var numbers []int64
	for _, tag := range []string{"v0.17.0", "v0.18.0"} {
		rep, err := Run(ctx, f, catalog(t), proposal(tag))
		if err != nil {
			t.Fatal(err)
		}
		numbers = append(numbers, rep.RefusedIssue)
	}
	if numbers[0] != numbers[1] || slices.Contains([]int64{other.Number, quote.Number}, numbers[0]) {
		t.Fatalf("reported in %v, want one issue of its own", numbers)
	}
	is, err := f.GetIssue(ctx, numbers[0])
	if err != nil || !strings.Contains(is.Body, "`v0.18.0`") || strings.Contains(is.Body, "v0.17.0") {
		t.Errorf("the issue must name the newer release: %v\n%s", err, is.Body)
	}
	for _, want := range []forge.Issue{other, quote} {
		if got, err := f.GetIssue(ctx, want.Number); err != nil || got.Body != want.Body {
			t.Errorf("#%d changed: %q, %v", want.Number, got.Body, err)
		}
	}
}

// By hand, and in a dry run, a refusal still fails and writes nothing.
func TestARefusalFailsOutsideTheJob(t *testing.T) {
	dry := proposal("v0.17.0")
	dry.DryRun = true
	for name, o := range map[string]Options{"by hand": opts("v0.17.0"), "dry run of the job": dry} {
		t.Run(name, func(t *testing.T) {
			f := onboarded(t, "v0.16.0")
			strandTicket(f)
			_, err := Run(context.Background(), f, catalog(t), o)
			var refused *Refusal
			if !errors.As(err, &refused) || refused.Cause != CauseWorkflowVersion {
				t.Fatalf("err = %v, want a refusal", err)
			}
			if n := len(ignored(t, f, true)); n != 0 {
				t.Errorf("%d issues opened", n)
			}
		})
	}
}

// noIssues is a repository where the bot cannot open an issue.
type noIssues struct{ *fakeAdmin }

func (noIssues) CreateIssue(context.Context, string, string, []string) (forge.Issue, error) {
	return forge.Issue{}, forge.ErrForbidden
}

func TestProposeStillFails(t *testing.T) {
	t.Run("when the issue cannot be written", func(t *testing.T) {
		f := onboarded(t, "v0.16.0")
		strandTicket(f)
		_, err := Run(context.Background(), noIssues{f}, catalog(t), proposal("v0.17.0"))
		if !errors.Is(err, forge.ErrForbidden) || !strings.Contains(err.Error(), "homelab/cqrs#7") {
			t.Fatalf("err = %v, want the refusal and why no issue says so", err)
		}
	})
	t.Run("on an error that is no refusal", func(t *testing.T) {
		f := onboarded(t, "v0.16.0")
		f.prErr = errors.New("502 bad gateway")
		_, err := Run(context.Background(), f, catalog(t), proposal("v0.17.0"))
		if !errors.Is(err, f.prErr) {
			t.Fatalf("err = %v", err)
		}
		if n := len(ignored(t, f, true)); n != 0 {
			t.Errorf("%d issues opened for an error of the platform", n)
		}
	})
}

// Every cause, the merge's included, has an issue that says what is blocked and what to do.
func TestReportRefusalOfEachCause(t *testing.T) {
	ctx := context.Background()
	f := onboarded(t, "v0.16.0")
	causes := []Cause{CauseWorkflowVersion, CauseModelAlias, CauseProjectConfig, CauseWorkflowsPermission, CauseMergeRefused}
	if len(causeText) != len(causes) {
		t.Fatalf("%d causes have a text, want %d", len(causeText), len(causes))
	}
	titles := map[string]bool{}
	for _, c := range causes {
		n, _, err := reportRefusal(ctx, f, &Refusal{c, errors.New("because")}, "v0.17.0")
		if err != nil {
			t.Fatal(err)
		}
		is, err := f.GetIssue(ctx, n)
		if err != nil {
			t.Fatal(err)
		}
		if causeText[c].title == "" || causeText[c].fix == "" || !strings.Contains(is.Body, "because") {
			t.Errorf("%s: %q\n%s", c, is.Title, is.Body)
		}
		titles[is.Title] = true
	}
	if len(titles) != len(causes) || len(ignored(t, f, true)) != len(causes) {
		t.Errorf("one issue per cause: %v", titles)
	}
}
