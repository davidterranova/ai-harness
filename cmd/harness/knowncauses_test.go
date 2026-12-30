package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/knowncauses"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/upgrade"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// harnessCopy is a copy of the harness directory with list as its known causes, or without them when
// list is empty.
func harnessCopy(t *testing.T, list string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "harness")
	if err := os.CopyFS(dir, os.DirFS("../../harness")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, knowncauses.File)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if list != "" {
		put(t, file, list)
	}
	return dir
}

// badList has an entry without an identifying text.
const badList = "causes:\n  - {name: No shell, texts: []}\n"

// #755 AC-16, FR-11: `harness validate` passes with the shipped list, and fails on a missing or an
// invalid one, naming the file, the entry and the error (each error is a case of internal/knowncauses).
func TestValidateChecksTheKnownCauses(t *testing.T) {
	project := filepath.Join(t.TempDir(), "project.yaml")
	put(t, project, "workflows:\n  default: feature\n  enabled:\n    feature: 8\n")
	tests := []struct {
		name, harness string
		want          []string // in the error; nil for none
	}{
		{"the shipped list", "../../harness", nil},
		{"a missing list", harnessCopy(t, ""), []string{knowncauses.File}},
		{"an invalid list", harnessCopy(t, badList), []string{knowncauses.File, `entry 1 ("No shell"): no identifying text`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := run(t.Context(), []string{"validate", "--harness", tt.harness, "--project", project}, io.Discard, io.Discard, func(string) string { return "" })
			if (err != nil) != (tt.want != nil) {
				t.Fatalf("validate = %v", err)
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("validate = %v, want %q", err, want)
				}
			}
		})
	}
}

// harnessForge is the Gitea of the harness's own repository, in memory: a transport, since the digest
// reads the state of a fix only at the address upgrade.HarnessURL. Ticket #4 has one run that reported
// problem, the ticket #20 is closed, and every read of #21 fails. posted is the body of the issue opened.
type harnessForge struct {
	t       *testing.T
	problem string
	posted  string
}

func (f *harnessForge) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	f.serve(w, r)
	return w.Result(), nil
}

func (f *harnessForge) serve(w http.ResponseWriter, r *http.Request) {
	bot := map[string]any{"login": "ai-bot"}
	now := time.Now().Add(-time.Minute).UTC()
	comment := map[string]any{"id": 1, "user": bot, "created_at": now.Format(time.RFC3339), "issue_url": upgrade.HarnessURL + "/issues/4",
		"body": "✅ done\n\n" + usage.Format(usage.Record{Version: usage.Version, RunID: "1-c1", Agent: "reviewer", Model: "m", Outcome: usage.OK, End: now, Ticket: 4, Problems: []string{f.problem}})}
	issue := func(n int, state string) map[string]any {
		return map[string]any{"number": n, "title": "Export", "state": state}
	}
	answers := map[string]any{
		"GET /user":              bot,
		"GET ":                   map[string]any{"default_branch": "main"},
		"GET /issues":            []any{issue(4, "open")},
		"GET /issues/4":          issue(4, "open"),
		"GET /issues/20":         issue(20, "closed"),
		"GET /issues/comments":   []any{comment},
		"GET /issues/4/comments": []any{comment},
		"GET /pulls":             []any{},
		"GET /labels":            []any{map[string]any{"id": 3, "name": "harness/ignore"}},
		"GET /tags":              []any{},
		"PATCH /labels/3":        map[string]any{"id": 3, "name": "harness/ignore"},
		"POST /issues":           issue(7, "open"),
	}
	path := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/api/v1"), "/repos/homelab/ai-harness")
	if path == "/issues/21" {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	answer, ok := answers[r.Method+" "+path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPost {
		var in struct{ Body string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			f.t.Errorf("read the issue: %v", err)
		}
		f.posted = in.Body
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(answer); err != nil {
		f.t.Errorf("answer %s: %v", path, err)
	}
}

// #755 AC-11, AC-12, NFR-3, NFR-5: `harness digest` posts the digest and succeeds when the list of known
// causes is missing or invalid, or when the state of a fix cannot be read; each is logged as a warning.
func TestTheDigestIsPostedWithoutTheKnownCauses(t *testing.T) {
	const list = "causes:\n  - {name: Done, texts: [scout], fix: 20}\n  - {name: Shell, texts: [no shell], fix: 21}\n"
	link := func(n string) string { return "[#" + n + "](" + upgrade.HarnessURL + "/issues/" + n + ")" }
	tests := []struct {
		name, list, problem string
		posted              []string
		warning             []string // in one warning; nil for none
	}{
		{"a fixed cause", list, "the SCOUT is gone", []string{"| `Done` | fixed by " + link("20") + " | 1 |"}, nil},
		{"the fix cannot be read", list, "no  shell", []string{"| `Shell` | not checked (" + link("21") + ") | 1 |"}, []string{"fix=21", "503"}},
		{"a missing list", "", "no shell", []string{"could not be read, so every line is grouped by exact text: `", "no such file", "| `no shell` | no known cause | 1 |"},
			[]string{"known causes not read", knowncauses.File}},
		{"an invalid list", badList, "no shell", []string{"entry 1 (\"No shell\"): no identifying text", "| `no shell` | no known cause | 1 |"},
			[]string{"known causes not read", "no identifying text"}},
	}
	server, repo, _ := strings.Cut(upgrade.HarnessURL, "/homelab/")
	env := map[string]string{"FORGE_KIND": "gitea", "FORGE_URL": server, "FORGE_REPO": "homelab/" + repo, "FORGE_TOKEN": "x"}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &harnessForge{t: t, problem: tt.problem}
			transport := http.DefaultTransport
			http.DefaultTransport = f
			t.Cleanup(func() { http.DefaultTransport = transport })
			var logs strings.Builder
			err := run(t.Context(), []string{"digest", "--no-retro", "--harness", harnessCopy(t, tt.list)}, io.Discard, &logs, func(k string) string { return env[k] })
			if err != nil {
				t.Fatalf("digest = %v, want nil\n%s", err, logs.String())
			}
			for _, want := range tt.posted {
				if !strings.Contains(f.posted, want) {
					t.Errorf("the digest misses %q:\n%s", want, f.posted)
				}
			}
			var warning string
			for _, l := range strings.Split(logs.String(), "\n") {
				if strings.Contains(l, "level=WARN") && strings.Contains(l, "known cause") {
					warning += l
				}
			}
			if (warning != "") != (tt.warning != nil) {
				t.Errorf("warnings %q, want %q", warning, tt.warning)
			}
			for _, want := range tt.warning {
				if !strings.Contains(warning, want) {
					t.Errorf("warnings %q miss %q", warning, want)
				}
			}
		})
	}
}
