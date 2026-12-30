package digest

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

const releasesPointer = "Pending release notes are in `docs/releases.d/`, one file per change: the release gathers them into its section below."

// releasesFile is a docs/releases.md whose "## Unreleased" section holds the pointer and the entries.
func releasesFile(entries ...string) *fstest.MapFile {
	body := "# Release notes\n\nIntro.\n\n## Unreleased\n\n" + releasesPointer + "\n\n"
	for _, e := range entries {
		body += e + "\n"
	}
	return &fstest.MapFile{Data: []byte(body + "\n## v0.14.1\n\n- **Released (#1).** **Action:** none.\n")}
}

func note(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }

// tagged is an in-memory forge with the given tags, each on a commit of 2026-12-15.
func tagged(tags ...string) *forge.Memory {
	m := forge.NewMemory(nil)
	for i, tag := range tags {
		m.SetTag(tag, time.Date(2026, 12, 15, 23, 30, i, 0, time.FixedZone("UTC-1", -3600)).Add(-time.Duration(i)*24*time.Hour))
	}
	return m
}

func TestReleaseSection(t *testing.T) {
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	from, to := time.Date(2026, 12, 14, 7, 0, 0, 0, time.UTC), time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)
	twoNotes := fstest.MapFS{
		"docs/releases.md":        releasesFile("- **One (#1).**", "  more of one. **Action:** none.", "* **Two (#2).** **Action:** none.", "- **Three (#3).** **Action:** required. Act."),
		"docs/releases.d/552.md":  note("- **A note (#552).** **Action:** none.\n"),
		"docs/releases.d/9-ci.md": note("\n- **Another (#9).** **Action:** optional. Look.\n\n"),
	}
	unreadable := tagged()
	unreadable.TagsErr = errors.New("HTTP 500: tags are down")
	tests := []struct {
		name     string
		checkout fstest.MapFS
		src      *forge.Memory
		want     []string
		wantNot  []string
	}{
		{
			name:     "AC-13: notes and carried entries since the highest release tag",
			checkout: twoNotes,
			// The date is the one of v0.14.1, taken in UTC; v0.14.1 is chosen over a lower release, a
			// pre-release and a tag that is no release.
			src: func() *forge.Memory {
				m := tagged("v0.9.0", "v0.14.0", "v0.15.0-rc1", "v1.0", "latest", "v0.14.01")
				m.SetTag("v0.14.1", time.Date(2026, 12, 15, 23, 30, 0, 0, time.FixedZone("UTC-0", 0)))
				return m
			}(),
			want: []string{"\n## Releases\n\n5 entries wait for a release since v0.14.1 (2026-12-15).\n"},
		},
		{
			name:     "AC-14: nothing waits with only the pointer",
			checkout: fstest.MapFS{"docs/releases.md": releasesFile(), "docs/releases.d/10.md": note("  \n")},
			src:      tagged("v0.14.1"),
			want:     []string{"\n## Releases\n\nNothing waits for a release. The last release is v0.14.1 (2026-12-16).\n"},
			// An empty note is not counted either.
		},
		{
			name:     "AC-14: nothing waits without a notes folder",
			checkout: fstest.MapFS{"docs/releases.md": releasesFile()},
			src:      tagged("v0.14.1"),
			want:     []string{"Nothing waits for a release."},
			wantNot:  []string{"the cut will refuse"},
		},
		{
			name:     "AC-16: the last release cannot be read",
			checkout: twoNotes,
			src:      unreadable,
			want:     []string{"5 entries wait for a release; the last release could not be read: HTTP 500: tags are down.\n"},
		},
		{
			name:     "AC-17: no release tag",
			checkout: twoNotes,
			src:      tagged("latest", "v1.0"),
			want:     []string{"5 entries wait for a release; there is no release yet.\n"},
		},
		{
			name:     "AC-17: nothing waits and no release",
			checkout: fstest.MapFS{"docs/releases.md": releasesFile()},
			src:      tagged(),
			want:     []string{"Nothing waits for a release. There is no release yet.\n"},
		},
		{
			name: "AC-18: what the cut refuses is named and not counted",
			checkout: fstest.MapFS{
				"docs/releases.md":           releasesFile("Some text.", "", "- **One (#1).** **Action:** none.", "- **Old (#2).**", "  No level."),
				"docs/releases.d/README.md":  note("How to write a note.\n"),
				"docs/releases.d/10.md":      note("- **Ten (#10).** **Action:** none.\n"),
				"docs/releases.d/16.md":      note("- **No level (#16).** No change needed.\n"),
				"docs/releases.d/17.md":      note("No list item. **Action:** none.\n"),
				"docs/releases.d/18.md":      note("- **One of two (#18).** **Action:** none.\n- **Two.** **Action:** none.\n"),
				"docs/releases.d/11.md":      note(" \t\n\n"),
				"docs/releases.d/sub/12.md":  note("- **Twelve (#12).**\n"),
				"docs/releases.d/13.md":      {Data: []byte("10.md"), Mode: fs.ModeSymlink},
				"docs/releases.d/012.md":     note("- **Zero-led (#12).**\n"),
				"docs/releases.d/14-Ci.md":   note("- **Upper case (#14).**\n"),
				"docs/releases.d/15-ci.yaml": note("- **Not markdown (#15).**\n"),
			},
			src: tagged("v0.14.1"),
			want: []string{
				"2 entries wait for a release since v0.14.1 (2026-12-16).\n",
				"- `docs/releases.d/README.md` is not a release note (`<issue>.md` or `<issue>-<suffix>.md`): the cut will refuse it.\n",
				"- the release note `docs/releases.d/11.md` holds no entry: the cut will refuse it.\n",
				"- `docs/releases.d/sub` is not a release note",
				"- `docs/releases.d/13.md` is not a release note",
				"- `docs/releases.d/012.md` is not a release note",
				"- `docs/releases.d/14-Ci.md` is not a release note",
				"- `docs/releases.d/15-ci.yaml` is not a release note",
				"- the release note `docs/releases.d/16.md` has no readable action level: the cut will refuse it.\n",
				"- the release note `docs/releases.d/17.md` is not one entry: the cut will refuse it.\n",
				"- the release note `docs/releases.d/18.md` is not one entry: the cut will refuse it.\n",
				"- the text \"Some text.\" under the `## Unreleased` heading of `docs/releases.md` is in no entry: the cut will refuse it.\n",
				"- the entry \"- **Old (#2).**\" under the `## Unreleased` heading of `docs/releases.md` has no readable action level: the cut will refuse it.\n",
			},
		},
		{
			name: "AC-18: no Unreleased heading is named",
			checkout: fstest.MapFS{
				"docs/releases.md":      {Data: []byte("# Release notes\n\n## v0.14.1\n\n- **Released (#1).**\n")},
				"docs/releases.d/10.md": note("- **Ten (#10).** **Action:** none.\n"),
			},
			src: tagged("v0.14.1"),
			want: []string{
				"1 entry waits for a release since v0.14.1 (2026-12-16).\n",
				"- `docs/releases.md` has no `## Unreleased` heading: the cut will refuse it.\n",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Repo{Name: "homelab/ai-harness", ByStatus: map[string]int{}, Runs: map[string]AgentRuns{}}
			r.Releases = ReadReleases(context.Background(), tt.checkout, tt.src, discard)
			if r.Releases == nil {
				t.Fatal("no release section")
			}
			out := Render([]Repo{r}, from, to, "https://git")
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("digest misses %q:\n%s", w, out)
				}
			}
			for _, w := range tt.wantNot {
				if strings.Contains(out, w) {
					t.Errorf("digest holds %q:\n%s", w, out)
				}
			}
			if i, j := strings.Index(out, "## Waiting for a human"), strings.Index(out, "## Releases"); i < 0 || j < i {
				t.Errorf("the release section is not after Waiting for a human:\n%s", out)
			}
		})
	}
}

// AC-15: a checkout without docs/releases.md has no release section, and reads no tag.
func TestNoReleaseSectionWithoutReleasesFile(t *testing.T) {
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))
	src := tagged("v0.14.1")
	src.TagsErr = errors.New("must not be read")
	checkout := fstest.MapFS{"docs/releases.d/1.md": note("- **One (#1).**\n"), "README.md": note("hi\n")}
	if got := ReadReleases(context.Background(), checkout, src, discard); got != nil {
		t.Fatalf("ReadReleases = %+v, want nil", got)
	}
	from, to := time.Date(2026, 12, 14, 7, 0, 0, 0, time.UTC), time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)
	out := Render([]Repo{{Name: "homelab/cqrs", ByStatus: map[string]int{}, Runs: map[string]AgentRuns{}}}, from, to, "https://git")
	if strings.Contains(out, "## Releases") {
		t.Errorf("digest has a release section:\n%s", out)
	}
}

// AC-16, NFR-5: a failed tag read is logged, and the digest with its count and the error is posted.
func TestDigestIsPostedWhenTheLastReleaseCannotBeRead(t *testing.T) {
	var logged strings.Builder
	log := slog.New(slog.NewTextHandler(&logged, nil))
	mem := forge.NewMemory(nil)
	mem.TagsErr = errors.New("HTTP 502")
	checkout := fstest.MapFS{"docs/releases.md": releasesFile("- **One (#1).** **Action:** none."), "docs/releases.d/2.md": note("- **Two (#2).** **Action:** none.\n")}
	from, to := time.Date(2026, 12, 14, 7, 0, 0, 0, time.UTC), time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)
	ctx := context.Background()
	r := Collect(ctx, "homelab/ai-harness", mem, "ai-bot", budgets{}, nil, KnownCauses{}, from, to, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.Releases = ReadReleases(ctx, checkout, mem, log)
	is, err := Publish(ctx, mem, Title(to), Render([]Repo{r}, from, to, "https://git"))
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	got, err := mem.GetIssue(ctx, is.Number)
	if err != nil {
		t.Fatal(err)
	}
	if want := "2 entries wait for a release; the last release could not be read: HTTP 502."; !strings.Contains(got.Body, want) {
		t.Errorf("posted digest misses %q:\n%s", want, got.Body)
	}
	if !strings.Contains(logged.String(), "level=WARN") || !strings.Contains(logged.String(), "HTTP 502") {
		t.Errorf("the failed read is not logged as a warning: %s", logged.String())
	}
}

func TestCountPendingKeepsTheCutsOrder(t *testing.T) {
	checkout := fstest.MapFS{
		"docs/releases.md":           releasesFile(),
		"docs/releases.d/9.md":       note("- nine **Action:** none.\n"),
		"docs/releases.d/100.md":     note("- hundred **Action:** none.\n"),
		"docs/releases.d/552-b.md":   note("- b **Action:** none.\n"),
		"docs/releases.d/552.md":     note("- plain **Action:** none.\n"),
		"docs/releases.d/552-a-1.md": note("- a **Action:** none.\n"),
		"docs/releases.d/99.md":      note("- ninety-nine **Action:** none.\n"),
	}
	p, err := CountPending(checkout)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"docs/releases.d/552.md", "docs/releases.d/552-a-1.md", "docs/releases.d/552-b.md", "docs/releases.d/100.md", "docs/releases.d/99.md", "docs/releases.d/9.md"}
	if !slices.Equal(p.Notes, want) || p.Carried != 0 || len(p.Refused) != 0 {
		t.Errorf("CountPending = %+v, want notes %v", p, want)
	}
}

func TestHighestRelease(t *testing.T) {
	tests := []struct {
		tags []string
		want string
	}{
		{nil, ""},
		{[]string{"latest", "v1", "v1.2", "v1.2.3-rc1", "v01.2.3", "1.2.3"}, ""},
		{[]string{"v0.9.0", "v0.10.0", "v0.2.11"}, "v0.10.0"},
		{[]string{"v1.0.0", "v0.99.99", "v10.0.0", "v9.9.9"}, "v10.0.0"},
		{[]string{"v0.14.1", "v0.14.10", "v0.14.9"}, "v0.14.10"},
	}
	for _, tt := range tests {
		if got := HighestRelease(tt.tags); got != tt.want {
			t.Errorf("HighestRelease(%v) = %q, want %q", tt.tags, got, tt.want)
		}
	}
}
