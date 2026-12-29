package dispatch

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

type fakeMocks struct {
	files []string
	err   error
	base  string // where the files are read; "" for https://mocks.example/k/
}

func (f *fakeMocks) Publish(_ context.Context, _ int64, _ int, file string, _ []byte) (string, error) {
	f.files = append(f.files, file)
	return cmp.Or(f.base, "https://mocks.example/k/") + file, f.err
}

func TestMockupsArePublished(t *testing.T) {
	const page = "\n\nMOCKUP: list.html\n```html\n<!DOCTYPE html>\n<p>a</p>\n```\n"
	for name, tc := range map[string]struct {
		err          error
		want, absent string
	}{
		"published":     {want: "[list](https://mocks.example/k/list.html)", absent: "<p>a</p>"},
		"upload failed": {err: errors.New("down"), want: "Not published", absent: "mocks.example"},
	} {
		t.Run(name, func(t *testing.T) {
			rep := designerReply("first")
			rep.Text += page
			runner := &roleRunner{replies: map[string][]agent.Result{"refiner": {uxReportOf("required — a screen")}, "designer": {rep}}}
			mem, svc := uxSetup(t, runner, project.AutonomyStandard)
			mocks := &fakeMocks{err: tc.err}
			svc.Mocks = mocks
			ctx := context.Background()
			for _, step := range []string{"refine", "design"} {
				if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
					t.Fatalf("%s: RunState = %t, %v", step, ran, err)
				}
				if step == "refine" {
					command(t, mem, svc, "/ai approve")
				}
			}
			all := body(t, mem, 5) + lastComment(mem, 5)
			if !strings.Contains(all, tc.want) || strings.Contains(all, tc.absent) || len(mocks.files) != 1 {
				t.Errorf("published %v:\n%s", mocks.files, all)
			}
		})
	}
}

func TestMockupProblems(t *testing.T) {
	const ok = "<!DOCTYPE html><p>x</p>"
	for name, tc := range map[string]struct {
		files []mockup
		want  int
	}{
		"fine":       {[]mockup{{"a.html", ok}}, 0},
		"a path":     {[]mockup{{"../a.html", ok}}, 1},
		"not html":   {[]mockup{{"a.svg", ok}}, 1},
		"a fragment": {[]mockup{{"a.html", "<p>x</p>"}}, 1},
		"same name":  {[]mockup{{"a.html", ok}, {"a.html", ok}}, 1},
		"too large":  {[]mockup{{"a.html", ok + strings.Repeat("x", maxMockupBytes)}}, 1},
	} {
		if got := mockupProblems(tc.files); len(got) != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A designer that asks draws its options: the pages are published and never posted as text.
func TestMockupsOfAQuestion(t *testing.T) {
	const ask = "NEEDS_INPUT:\n1. Which layout?\n\n- (a) Tiles. Mock-up: `tiles.html`.\n\nRecommendation: (a).\n\nMOCKUP: tiles.html\n<!DOCTYPE html>\n<p>secretpage</p>\n"
	runner := &roleRunner{replies: map[string][]agent.Result{"refiner": {uxReportOf("required — a screen")}, "designer": {reply(ask, 0.5)}}}
	mem, svc := uxSetup(t, runner, project.AutonomyStandard)
	svc.Mocks = &fakeMocks{}
	ctx := context.Background()
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refine: %t, %v", ran, err)
	}
	command(t, mem, svc, "/ai approve")
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("design: %t, %v", ran, err)
	}
	got := lastComment(mem, 5)
	if !strings.Contains(got, `Mock-up: <a href="https://mocks.example/k/tiles.html" target="_blank">tiles</a>.`) || strings.Contains(got, "secretpage") || !strings.Contains(got, questionMarker) {
		t.Errorf("question:\n%s", got)
	}
}
