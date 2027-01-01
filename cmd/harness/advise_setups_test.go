package main

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/advise"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// separateRunners is the runners section of a setup whose jobs share no runner.
const separateRunners = "runners:\n  agent: {runs_on: agent}\n  sync: {runs_on: light}\n"

// githubPlatform is GitHub for onboard.Render, which asks only for the kind and the CI directory.
type githubPlatform struct{ forge.Platform }

func (githubPlatform) Kind() string  { return forge.KindGitHub }
func (githubPlatform) CIDir() string { return ".github" }

// advisePlatforms are the platforms a setup is rendered for.
func advisePlatforms() []forge.Platform {
	memory := forge.NewMemory(workflow.ExclusiveScopes)
	return []forge.Platform{memory, githubPlatform{memory}}
}

// onboardedSetup writes what a release generates for a repository with these lines of project.yaml, in a
// directory that is no git checkout, and a CI workflow named ci. change edits the content of each file.
func onboardedSetup(t *testing.T, p forge.Platform, release, lines string, change map[string]func(string) string) string {
	t.Helper()
	dir := adviseSetup(t, lines)
	raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(advise.ProjectFile)))
	if err != nil {
		t.Fatal(err)
	}
	cat, err := workflow.LoadCatalog(os.DirFS("../../harness/workflows"))
	if err != nil {
		t.Fatal(err)
	}
	proj, err := project.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	if proj, err = proj.Resolve(cat); err != nil {
		t.Fatal(err)
	}
	files, err := onboard.Render(p, cat, proj, onboard.Options{Version: release, SumsSHA256: strings.Repeat("0", 64)}, "main")
	if err != nil {
		t.Fatal(err)
	}
	files[advise.ProjectFile] = string(raw)
	files[p.CIDir()+"/workflows/ci.yaml"] = "name: ci\non: pull_request\n"
	for name, edit := range change {
		name = p.CIDir() + "/workflows/" + name
		before := files[name]
		if files[name] = edit(before); files[name] == before {
			t.Fatalf("%s is not changed", name)
		}
	}
	for name, content := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// improvableSetups are, for a platform, a setup that triggers every check but ci-workflows-unknown, and
// one that triggers that check.
func improvableSetups(t *testing.T, p forge.Platform) (most, unknown string) {
	t.Helper()
	most = onboardedSetup(t, p, "v0.24.0", sharedRunners, map[string]func(string) string{
		"agents.yaml": func(s string) string {
			return strings.Replace(s, "  pull_request_review_comment:\n    types: [created]\n", "", 1)
		},
		"harness.yaml": func(s string) string { return strings.Replace(s, "runs-on: self-hosted", "runs-on: old", 1) },
	})
	return most, onboardedSetup(t, p, version.Version, separateRunners+"ci_workflows: [gone]\n", nil)
}

func adviseArgs(dir string, p forge.Platform, more ...string) []string {
	return append([]string{"--dir", dir, "--platform", p.Kind(), "--default-branch", "main"}, more...)
}

// adviseJSON is the decoded result of a call, with the keys of each improvement.
func adviseJSON(t *testing.T, args ...string) (advise.Result, []map[string]string) {
	t.Helper()
	stdout, stderr, err := advised(t, append(args, "--format", "json")...)
	if err != nil || stderr != "" {
		t.Fatalf("err = %v, stderr = %q", err, stderr)
	}
	var r advise.Result
	var raw struct {
		Improvements []map[string]string `json:"improvements"`
	}
	for _, into := range []any{&r, &raw} {
		if err := json.Unmarshal([]byte(stdout), into); err != nil {
			t.Fatalf("%s: %v", stdout, err)
		}
	}
	return r, raw.Improvements
}

func adviseIDs(r advise.Result) (improvements, unchecked []advise.ID) {
	for _, i := range r.Improvements {
		improvements = append(improvements, i.ID)
	}
	for _, u := range r.Unchecked {
		unchecked = append(unchecked, u.ID)
	}
	return improvements, unchecked
}

// TestAdviseFindsEveryImprovement: two setups trigger the five checks on each platform, each entry has
// every field, the text shows the same, and the files stay as they were (AC-1, AC-2, AC-42).
func TestAdviseFindsEveryImprovement(t *testing.T) {
	for _, p := range advisePlatforms() {
		t.Run(p.Kind(), func(t *testing.T) {
			most, unknown := improvableSetups(t, p)
			for _, tt := range []struct {
				dir        string
				want       []advise.ID
				minRelease map[advise.ID]string
			}{
				{most, []advise.ID{advise.RunnersShared, advise.CIWorkflowsUnset, advise.GeneratedFilesOutdated, advise.HarnessEventMissing}, map[advise.ID]string{advise.CIWorkflowsUnset: "v0.25.0"}},
				{unknown, []advise.ID{advise.CIWorkflowsUnknown}, nil},
			} {
				before := readTree(t, tt.dir)
				r, raw := adviseJSON(t, adviseArgs(tt.dir, p)...)
				if got, unchecked := adviseIDs(r); r.Status != advise.StatusImprovements || !slices.Equal(got, tt.want) || len(unchecked) > 0 {
					t.Fatalf("result = %+v, want the improvements %v alone", r, tt.want)
				}
				text, _, err := advised(t, adviseArgs(tt.dir, p)...)
				if err != nil {
					t.Fatal(err)
				}
				for i, fields := range raw {
					want := []string{"action", "docs_url", "found", "id", "why"}
					if release := tt.minRelease[tt.want[i]]; release != "" {
						want = []string{"action", "docs_url", "found", "id", "min_release", "why"}
						if fields["min_release"] != release {
							t.Errorf("%s: min_release = %q, want %q", fields["id"], fields["min_release"], release)
						}
					}
					checkNames(t, "fields of "+fields["id"], slices.Collect(maps.Keys(fields)), want...)
					for name, value := range fields {
						if value == "" || !strings.Contains(text, value) {
							t.Errorf("%s: %s is %q, which the text lacks:\n%s", fields["id"], name, value, text)
						}
					}
				}
				if after := readTree(t, tt.dir); !maps.Equal(after, before) {
					t.Errorf("the directory holds %q, want %q as before the calls", after, before)
				}
			}
		})
	}
}

// TestAdviseOnACorrectSetup: every check is done and none finds anything (AC-3).
func TestAdviseOnACorrectSetup(t *testing.T) {
	for _, p := range advisePlatforms() {
		dir := onboardedSetup(t, p, version.Version, separateRunners+"ci_workflows: [ci]\n", nil)
		stdout, _, err := advised(t, adviseArgs(dir, p, "--format", "json")...)
		if want := "{\n  \"status\": \"none\",\n  \"improvements\": [],\n  \"unchecked\": []\n}\n"; err != nil || stdout != want {
			t.Errorf("%s: err = %v, json = %s\nwant %s", p.Kind(), err, stdout, want)
		}
	}
}

// TestAdviseWithUnreadableFiles: the undone checks are listed, with the path, and the text does not say
// that there is nothing to improve (AC-4, AC-5, AC-6, AC-35).
func TestAdviseWithUnreadableFiles(t *testing.T) {
	p := advisePlatforms()[0]
	const dir = ".gitea/workflows"
	onFiles := []advise.ID{advise.CIWorkflowsUnknown, advise.GeneratedFilesOutdated, advise.HarnessEventMissing}
	tests := []struct {
		name, runners string
		unreadable    []string
		status        advise.Status
		improvements  []advise.ID
		unchecked     []advise.ID
	}{
		{"AC-4", separateRunners, []string{dir}, advise.StatusIncomplete, nil, onFiles},
		{"AC-6", sharedRunners, []string{dir}, advise.StatusImprovements, []advise.ID{advise.RunnersShared}, onFiles},
		{"AC-35", separateRunners, []string{advise.ProjectFile, dir}, advise.StatusIncomplete, nil,
			[]advise.ID{advise.RunnersShared, advise.CIWorkflowsUnset, advise.CIWorkflowsUnknown, advise.GeneratedFilesOutdated, advise.HarnessEventMissing}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := adviseArgs(onboardedSetup(t, p, version.Version, tt.runners+"ci_workflows: [ci]\n", nil), p)
			for _, u := range tt.unreadable {
				args = append(args, "--unreadable", u)
			}
			r, _ := adviseJSON(t, args...)
			if improvements, unchecked := adviseIDs(r); r.Status != tt.status || !slices.Equal(improvements, tt.improvements) || !slices.Equal(unchecked, tt.unchecked) {
				t.Errorf("result = %+v, want %s, improvements %v, unchecked %v", r, tt.status, tt.improvements, tt.unchecked)
			}
			text, _, err := advised(t, args...)
			if err != nil || strings.Contains(text, "nothing to improve") {
				t.Errorf("err = %v, text:\n%s", err, text)
			}
			for _, u := range r.Unchecked {
				if !slices.ContainsFunc(tt.unreadable, func(p string) bool { return strings.Contains(u.Reason, p) }) || !strings.Contains(text, string(u.ID)+": "+u.Reason) {
					t.Errorf("%s: the reason %q names no path, or is not in the text:\n%s", u.ID, u.Reason, text)
				}
			}
		})
	}
}

// TestAdviseWithoutAPlatform: the checks on workflow files are undone, and name the flag (AC-39).
func TestAdviseWithoutAPlatform(t *testing.T) {
	p := advisePlatforms()[0]
	onFiles := []advise.ID{advise.CIWorkflowsUnset, advise.GeneratedFilesOutdated, advise.HarnessEventMissing}
	for _, tt := range []struct {
		name, runners           string
		improvements, unchecked []advise.ID
	}{
		{"the default runners", "", nil, append([]advise.ID{advise.RunnersShared}, onFiles...)},
		{"self-hosted", sharedRunners, []advise.ID{advise.RunnersShared}, onFiles},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, _ := adviseJSON(t, "--dir", onboardedSetup(t, p, version.Version, tt.runners, nil), "--default-branch", "main")
			if improvements, unchecked := adviseIDs(r); !slices.Equal(improvements, tt.improvements) || !slices.Equal(unchecked, tt.unchecked) {
				t.Errorf("result = %+v, want improvements %v, unchecked %v", r, tt.improvements, tt.unchecked)
			}
			for _, u := range r.Unchecked {
				if !strings.Contains(u.Reason, "--platform") {
					t.Errorf("%s: %q does not name --platform", u.ID, u.Reason)
				}
			}
		})
	}
}

// TestAdviseReachesNothing: variables that name a server change nothing and bring it no request, and the
// result is whole with no token, no Claude credential and no command to run (AC-26, AC-27, NFR-2, NFR-4).
func TestAdviseReachesNothing(t *testing.T) {
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusTeapot)
	}))
	defer server.Close()
	call := func(t *testing.T, args []string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		if err := run(context.Background(), append([]string{"advise"}, args...), &out, &errOut, os.Getenv); err != nil || errOut.Len() > 0 {
			t.Fatalf("err = %v, stderr = %q", err, errOut.String())
		}
		return out.String()
	}
	for _, p := range advisePlatforms() {
		most, unknown := improvableSetups(t, p)
		for _, dir := range []string{most, unknown} {
			t.Run(p.Kind(), func(t *testing.T) {
				for _, name := range []string{"FORGE_KIND", "FORGE_URL", "FORGE_TOKEN", "FORGE_REPO", "GITEA_URL", "GITEA_TOKEN", "GITEA_REPO", "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "PATH", "HOME"} {
					t.Setenv(name, "")
				}
				bare := call(t, adviseArgs(dir, p))
				for name, value := range map[string]string{"FORGE_KIND": p.Kind(), "FORGE_URL": server.URL, "FORGE_TOKEN": "t", "FORGE_REPO": "o/r", "HTTP_PROXY": server.URL, "HTTPS_PROXY": server.URL} {
					t.Setenv(name, value)
				}
				if got := call(t, adviseArgs(dir, p)); got != bare || !strings.Contains(got, "Status: improvements") {
					t.Errorf("with the variables:\n%s\nwithout:\n%s", got, bare)
				}
			})
		}
	}
	if n := requests.Load(); n != 0 {
		t.Errorf("the server received %d requests", n)
	}
}
