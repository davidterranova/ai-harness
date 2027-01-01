package advise

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
)

const workflows = "workflows:\n  default: feature\n  enabled:\n    feature: latest\n"

// withRunners is a setup whose project.yaml has the given runs_on values; an empty one is left out.
func withRunners(agent, sync string) fstest.MapFS {
	text := workflows
	if agent != "" || sync != "" {
		text += "runners:\n"
	}
	if agent != "" {
		text += "  agent:\n    runs_on: " + agent + "\n"
	}
	if sync != "" {
		text += "  sync:\n    runs_on: " + sync + "\n"
	}
	return setupWith(text)
}

func setupWith(project string) fstest.MapFS {
	return fstest.MapFS{ProjectFile: {Data: []byte(project)}}
}

// TestRunnersShared covers FR-9, FR-19, EC-20, AC-9 and AC-10.
func TestRunnersShared(t *testing.T) {
	tests := []struct {
		name, agent, sync, platform string
		want                        Status
		mentions                    []string // in found, or in the reason
	}{
		{"same labels in another order", "[self-hosted, linux]", "[linux, self-hosted]", forge.KindGitea, StatusImprovements, []string{"linux, self-hosted", "self-hosted, linux"}},
		{"sync is a subset", "[self-hosted, linux, x64]", "[self-hosted]", forge.KindGitHub, StatusImprovements, []string{"self-hosted, linux, x64"}},
		{"sync has a label of its own", "[self-hosted, linux]", "[self-hosted, light]", forge.KindGitea, StatusNone, nil},
		{"agent is a subset", "self-hosted", "[self-hosted, light]", forge.KindGitea, StatusNone, nil},
		{"labels are compared as written", "Linux", "linux", forge.KindGitea, StatusNone, nil},
		{"defaults on gitea", "", "", forge.KindGitea, StatusImprovements, []string{"ubuntu-latest, the default"}},
		{"defaults on github", "", "", forge.KindGitHub, StatusNone, nil},
		{"defaults, no platform", "", "", "", StatusIncomplete, []string{"--platform", "ubuntu-latest"}},
		{"default sync among the agent labels", "[ubuntu-latest, gpu]", "", forge.KindGitHub, StatusNone, nil},
		{"two labels are not a hosted runner", "[ubuntu-latest, gpu]", "[gpu, ubuntu-latest]", forge.KindGitHub, StatusImprovements, nil},
		{"self-hosted, no platform", "self-hosted", "self-hosted", "", StatusImprovements, nil},
		{"hosted sync not shared, no platform", "self-hosted", "ubuntu-24.04", "", StatusNone, nil},
		{"a control character is quoted", `"a\e[31m"`, `"a\e[31m"`, forge.KindGitea, StatusImprovements, []string{`"a\x1b[31m"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := Run(withRunners(tt.agent, tt.sync), Input{Platform: tt.platform})
			if err != nil {
				t.Fatal(err)
			}
			if r.Status != tt.want {
				t.Fatalf("status = %s, want %s: %+v", r.Status, tt.want, r)
			}
			var said string
			switch tt.want {
			case StatusImprovements:
				if len(r.Improvements) != 1 || len(r.Unchecked) != 0 || r.Improvements[0].ID != RunnersShared {
					t.Fatalf("result = %+v, want %s alone, once", r, RunnersShared)
				}
				said = r.Improvements[0].Found
			case StatusIncomplete:
				if len(r.Improvements) != 0 || len(r.Unchecked) != 1 || r.Unchecked[0].ID != RunnersShared {
					t.Fatalf("result = %+v, want %s unchecked alone, once", r, RunnersShared)
				}
				said = r.Unchecked[0].Reason
			}
			for _, m := range tt.mentions {
				if !strings.Contains(said, m) {
					t.Errorf("%q does not mention %q", said, m)
				}
			}
		})
	}
}

// deniedFS fails to open anything, with an error other than "does not exist".
type deniedFS struct{}

func (deniedFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
}

// TestProjectFileDoubts: a project.yaml that is declared, unreadable or refused leaves the check undone,
// with a reason on one line (EC-6, EC-7, FR-18, NFR-6).
func TestProjectFileDoubts(t *testing.T) {
	shared := withRunners("self-hosted", "self-hosted")
	tests := []struct {
		name       string
		fsys       fs.FS
		unreadable []string
		want       []string
	}{
		{"declared, on the disk", shared, []string{ProjectFile}, []string{ProjectFile, "--unreadable"}},
		{"declared, not on the disk", fstest.MapFS{}, []string{ProjectFile}, []string{ProjectFile, "--unreadable"}},
		{"its directory declared", shared, []string{"docs", ".ai-harness"}, []string{ProjectFile, "--unreadable"}},
		{"everything declared", fstest.MapFS{}, []string{"."}, []string{ProjectFile, "--unreadable"}},
		{"not permitted", deniedFS{}, nil, []string{ProjectFile, "permission denied"}},
		{"a directory", fstest.MapFS{ProjectFile: {Mode: fs.ModeDir}}, nil, []string{ProjectFile, "not a regular file"}},
		{"unknown keys", setupWith(workflows + "nope: 1\nnada: 2\n"), nil, []string{ProjectFile, "field nope not found", "field nada not found"}},
		{"a control character is quoted", setupWith(workflows + `"a\e[31mb": 1` + "\n"), nil, []string{ProjectFile, `a\x1b[31mb`}},
		{"empty", setupWith(""), nil, []string{ProjectFile, "decode project config"}},
		{"refused runners", setupWith(workflows + "runners:\n  sync:\n    setup: [make]\n    options: --init\n"), nil, []string{"runners.sync.options", "; runners.sync.setup"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := Run(tt.fsys, Input{Platform: forge.KindGitea, Unreadable: tt.unreadable})
			if err != nil {
				t.Fatal(err)
			}
			if r.Status != StatusIncomplete || len(r.Improvements) != 0 || len(r.Unchecked) != 1 || r.Unchecked[0].ID != RunnersShared {
				t.Fatalf("result = %+v, want %s unchecked alone", r, RunnersShared)
			}
			reason := r.Unchecked[0].Reason
			for _, w := range tt.want {
				if !strings.Contains(reason, w) {
					t.Errorf("reason %q does not mention %q", reason, w)
				}
			}
			if strings.Contains(reason, "\n") {
				t.Errorf("reason %q is on several lines", reason)
			}
		})
	}
}

// TestUnrelatedDeclarationsHaveNoEffect: a declared path covers itself and what lies under it only.
func TestUnrelatedDeclarationsHaveNoEffect(t *testing.T) {
	fsys := withRunners("self-hosted", "self-hosted")
	want, err := Run(fsys, Input{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := Run(fsys, Input{Unreadable: []string{".ai-harness/project", ".ai-harness/project.yaml.bak", "docs", ".ai"}})
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("result = %+v, %v; want %+v", got, err, want)
	}
}

// TestMissingProjectFile: without a project.yaml there is no setup to judge (EC-2).
func TestMissingProjectFile(t *testing.T) {
	_, err := Run(fstest.MapFS{"README.md": {}}, Input{})
	if err == nil {
		t.Fatal("no error")
	}
	for _, w := range []string{ProjectFile, "not onboarded", "--unreadable"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error %q does not mention %q", err, w)
		}
	}
}

// TestSymbolicLinks: a link that leaves the directory, or leads nowhere, is unreadable: neither followed
// nor taken for a missing file (TD-4).
func TestSymbolicLinks(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "project.yaml"), []byte(workflows), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct{ name, link, target string }{
		{"file that leaves", ProjectFile, filepath.Join(outside, "project.yaml")},
		{"directory that leaves", ".ai-harness", outside},
		{"file that leads nowhere", ProjectFile, "nowhere.yaml"},
		{"directory that leads nowhere", ".ai-harness", "nowhere"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			link := filepath.Join(dir, tt.link)
			if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(tt.target, link); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			r, err := Run(root.FS(), Input{Platform: forge.KindGitea})
			if err != nil {
				t.Fatal(err)
			}
			if r.Status != StatusIncomplete || !strings.Contains(r.Unchecked[0].Reason, ProjectFile) {
				t.Errorf("result = %+v, want the check undone, naming %s", r, ProjectFile)
			}
		})
	}
}

// TestResult: the lists and the status follow from the outcomes, and an improvement wins over a doubt
// (FR-5, FR-8, TD-5).
func TestResult(t *testing.T) {
	found := &Improvement{Found: "f"}
	tests := []struct {
		name       string
		outcomes   []outcome
		want       Status
		improved   int
		unchecked  int
		lastReason string
	}{
		{"nothing", []outcome{{}, {}}, StatusNone, 0, 0, ""},
		{"a doubt", []outcome{{}, {reasons: []string{"a", "b"}}}, StatusIncomplete, 0, 1, "a; b"},
		{"both", []outcome{{improvement: found}, {reasons: []string{"a"}}}, StatusImprovements, 1, 1, "a"},
		{"a certain finding with a doubt", []outcome{{improvement: found, reasons: []string{"a"}}}, StatusImprovements, 1, 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var r Result
			for i, o := range tt.outcomes {
				r.add([]ID{RunnersShared, CIWorkflowsUnset}[i], o)
			}
			r.settle()
			if r.Status != tt.want || len(r.Improvements) != tt.improved || len(r.Unchecked) != tt.unchecked {
				t.Fatalf("result = %+v", r)
			}
			if tt.lastReason != "" && r.Unchecked[len(r.Unchecked)-1].Reason != tt.lastReason {
				t.Errorf("reason = %q, want %q", r.Unchecked[0].Reason, tt.lastReason)
			}
		})
	}
}

// TestWriteText: the text holds every value of the result, and only StatusNone says that there is
// nothing to improve (FR-7).
func TestWriteText(t *testing.T) {
	improvement := Improvement{ID: RunnersShared, Found: "the-found", Why: "the-why", Action: "the-action", DocsURL: "the-url", MinRelease: "v9.9.9"}
	undone := Unchecked{ID: CIWorkflowsUnset, Reason: "the-reason"}
	const nothing = "nothing to improve"
	tests := []struct {
		name     string
		r        Result
		want     []string
		wantNone bool
	}{
		{"improvements", Result{Status: StatusImprovements, Improvements: []Improvement{improvement}, Unchecked: []Unchecked{undone}},
			[]string{"improvements", "runners-shared", "the-found", "the-why", "the-action", "the-url", "v9.9.9", "ci-workflows-unset", "the-reason"}, false},
		{"incomplete", Result{Status: StatusIncomplete, Unchecked: []Unchecked{undone}},
			[]string{"incomplete", "some checks could not be done", "ci-workflows-unset", "the-reason"}, false},
		{"none", Result{Status: StatusNone}, []string{"none"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b bytes.Buffer
			if err := tt.r.Write(&b, FormatText); err != nil {
				t.Fatal(err)
			}
			for _, w := range tt.want {
				if !strings.Contains(b.String(), w) {
					t.Errorf("the text lacks %q:\n%s", w, b.String())
				}
			}
			if got := strings.Contains(b.String(), nothing); got != tt.wantNone {
				t.Errorf("says %q: %t, want %t:\n%s", nothing, got, tt.wantNone, b.String())
			}
		})
	}
}

// TestWriteJSONMinRelease: min_release is a field of an improvement only when one is needed (FR-3).
func TestWriteJSONMinRelease(t *testing.T) {
	for _, release := range []string{"", "v9.9.9"} {
		t.Run("release "+release, func(t *testing.T) {
			r, err := Run(withRunners("self-hosted", "self-hosted"), Input{})
			if err != nil || len(r.Improvements) != 1 {
				t.Fatalf("result = %+v, %v; want one improvement", r, err)
			}
			if r.Improvements[0].MinRelease != "" {
				t.Errorf("%s needs %s, want no release", RunnersShared, r.Improvements[0].MinRelease)
			}
			r.Improvements[0].MinRelease = release
			var b bytes.Buffer
			if err := r.Write(&b, FormatJSON); err != nil {
				t.Fatal(err)
			}
			var got struct {
				Improvements []map[string]string `json:"improvements"`
			}
			if err := json.Unmarshal(b.Bytes(), &got); err != nil || len(got.Improvements) != 1 {
				t.Fatalf("%s: %v", b.String(), err)
			}
			if v, ok := got.Improvements[0]["min_release"]; ok != (release != "") || v != release {
				t.Errorf("min_release = %q, present: %t; want %q, present only when needed", v, ok, release)
			}
		})
	}
}

// TestWriteJSON: both lists are present when empty (FR-4).
func TestWriteJSON(t *testing.T) {
	tests := []struct {
		name, agent, platform, want string
	}{
		{"none", "gpu", forge.KindGitea, `{
  "status": "none",
  "improvements": [],
  "unchecked": []
}
`},
		{"incomplete", "", "", `{
  "status": "incomplete",
  "improvements": [],
  "unchecked": [
    {
      "id": "runners-shared",
      "reason": "whether ubuntu-latest is a hosted runner depends on the platform: give --platform"
    }
  ]
}
`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := Run(withRunners(tt.agent, ""), Input{Platform: tt.platform})
			if err != nil {
				t.Fatal(err)
			}
			var b bytes.Buffer
			if err := r.Write(&b, FormatJSON); err != nil {
				t.Fatal(err)
			}
			if b.String() != tt.want {
				t.Errorf("json = %s\nwant %s", b.String(), tt.want)
			}
		})
	}
}

// brokenWriter fails every write.
type brokenWriter struct{}

var errBroken = errors.New("broken pipe")

func (brokenWriter) Write([]byte) (int, error) { return 0, errBroken }

func TestWriteErrors(t *testing.T) {
	var b bytes.Buffer
	if err := (Result{}).Write(&b, "xml"); err == nil || b.Len() > 0 {
		t.Errorf("unknown format: err = %v, output %q", err, b.String())
	}
	if err := (Result{}).Write(brokenWriter{}, FormatJSON); !errors.Is(err, errBroken) {
		t.Errorf("err = %v, want %v", err, errBroken)
	}
}

// TestDocsURL: the link of the improvement leads to a page and a section of this repository.
func TestDocsURL(t *testing.T) {
	r, err := Run(withRunners("self-hosted", "self-hosted"), Input{})
	if err != nil || len(r.Improvements) != 1 {
		t.Fatalf("result = %+v, %v", r, err)
	}
	rest, ok := strings.CutPrefix(r.Improvements[0].DocsURL, version.RepoURL+"/src/tag/"+version.Version+"/")
	page, section, hasSection := strings.Cut(rest, "#")
	if !ok || !hasSection {
		t.Fatalf("docs_url = %q", r.Improvements[0].DocsURL)
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(page)))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(string(raw)), "\n## "+section+"\n") {
		t.Errorf("%s has no section %q", page, section)
	}
}
