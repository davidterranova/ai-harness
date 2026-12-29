package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

// listed is a release as the API of the release host gives it, published age ago.
func listed(tag string, age time.Duration, extra string) string {
	return fmt.Sprintf(`{"tag_name":%q,"published_at":%q%s}`, tag, time.Now().Add(-age).UTC().Format(time.RFC3339), extra)
}

// AC-12, AC-24, NFR-7: under auto with a minimum age, the newest release that has reached it is printed,
// and a host that gives no list or no dates fails the job.
func TestNewReleaseWithAMinimumAge(t *testing.T) {
	const (
		workflows = "workflows: { default: feature, enabled: { feature: latest } }\n"
		auto      = workflows + "upgrades: auto\nupgrades_min_age: 6h\n"
		gitea     = "/api/v1/repos/o/h/releases"
		ghe       = "/api/v3/repos/o/h/releases"
		downloads = "/o/h/releases/download"
	)
	old := listed("v99.1.0", 8*time.Hour, "")
	young := listed("v99.2.0", time.Hour, "")
	tests := map[string]struct {
		project, base, api string
		pages              []string // of the list, by page number; an empty one follows
		want               string
		wantErr            string
		wantLog            []string
	}{
		"AC-12: the newest one old enough": {auto, downloads, gitea, []string{young + "," + old + "," + listed("v99.0.0", 90*time.Hour, "")}, "v99.1.0\n", "", []string{"release=v99.2.0"}},
		"the newest is old enough":         {auto, downloads, gitea, []string{old + "," + listed("v99.2.0", 7*time.Hour, "")}, "v99.2.0\n", "", nil},
		"on a later page":                  {auto, downloads, gitea, []string{young, old}, "v99.1.0\n", "", nil},
		"GitHub Enterprise Server":         {auto, downloads, ghe, []string{young + "," + old}, "v99.1.0\n", "", nil},
		"under a path":                     {auto, "/git" + downloads, "/git" + gitea, []string{old}, "v99.1.0\n", "", nil},
		"all too young":                    {auto, downloads, gitea, []string{young + "," + listed("v99.1.0", 2*time.Hour, "")}, "", "", []string{"release=v99.2.0", "release=v99.1.0", "no newer release is old enough"}},
		"nothing newer":                    {auto, downloads, gitea, []string{listed(Version, 90*time.Hour, "")}, "", "", nil},
		"no draft, pre-release or other tag": {auto, downloads, gitea, []string{old + "," + listed("v99.3.0", 9*time.Hour, `,"prerelease":true`) + `,{"tag_name":"v99.4.0","draft":true},` + listed("nightly", 9*time.Hour, "")},
			"v99.1.0\n", "", nil},
		"a draft hides no release of its tag": {auto, downloads, gitea, []string{`{"tag_name":"v99.1.0","draft":true},` + old}, "v99.1.0\n", "", nil},
		"no date on an older release":         {auto, downloads, gitea, []string{old + `,{"tag_name":"` + Version + `"}`}, "v99.1.0\n", "", nil},

		"AC-24: no dates":        {auto, downloads, gitea, []string{`{"tag_name":"v99.1.0"}`}, "", "no publication date for v99.1.0", nil},
		"AC-24: a zero date":     {auto, downloads, gitea, []string{`{"tag_name":"v99.1.0","published_at":"0001-01-01T00:00:00Z"}`}, "", "no publication date for v99.1.0", nil},
		"AC-24: one has no date": {auto, downloads, gitea, []string{old + `,{"tag_name":"v99.2.0","published_at":null}`}, "", "no publication date for v99.2.0", nil},
		"AC-24: no API":          {auto, downloads, "/none", nil, "", "404 Not Found, not a list of releases", nil},
		"AC-24: an empty list":   {auto, downloads, gitea, nil, "", "lists no release of the harness", nil},
		"AC-24: not a list":      {auto, downloads, gitea, []string{`"x"],"y":[`}, "", "the answer is not a list of releases", nil},
		"another layout":         {auto, "/mirror", "/none", nil, "", "does not end in /releases/download", nil},

		"no effect under propose": {workflows + "upgrades_min_age: 6h\n", downloads, "/none", nil, "v99.9.9\n", "", nil},
		"no wait by default":      {workflows + "upgrades: auto\n", downloads, "/none", nil, "v99.9.9\n", "", nil},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/repos/o/r":
					_, _ = fmt.Fprint(w, `{"default_branch":"main","full_name":"o/r"}`)
				case "/api/v1/repos/o/r/contents/.ai-harness/project.yaml":
					_, _ = fmt.Fprintf(w, `{"type":"file","sha":"x","content":%q}`, base64.StdEncoding.EncodeToString([]byte(tc.project)))
				case downloads[:len(downloads)-len("download")] + "latest":
					w.Header().Set("Location", "/o/h/releases/tag/v99.9.9")
					w.WriteHeader(http.StatusSeeOther)
				case tc.api:
					if r.Header.Get("Authorization") != "token s3cr3t" {
						t.Errorf("the list was read without the token")
					}
					page := 0
					_, _ = fmt.Sscan(r.URL.Query().Get("page"), &page)
					content := ""
					if page >= 1 && page <= len(tc.pages) {
						content = tc.pages[page-1]
					}
					_, _ = fmt.Fprintf(w, "[%s]", content)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			env := map[string]string{"FORGE_KIND": "gitea", "FORGE_URL": srv.URL, "FORGE_TOKEN": "s3cr3t", "FORGE_REPO": "o/r", "HARNESS_DOWNLOAD_URL": srv.URL + tc.base}
			var out, log bytes.Buffer
			err := runNewRelease(context.Background(), nil, &out, &log, envOf(env))
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr) || !strings.Contains(err.Error(), "upgrades_min_age is 6h")) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
			if out.String() != tc.want {
				t.Errorf("printed %q, want %q (the job reads it)", out.String(), tc.want)
			}
			for _, want := range tc.wantLog {
				if !strings.Contains(log.String(), want) {
					t.Errorf("the log lacks %q:\n%s", want, log.String())
				}
			}
			if strings.Contains(log.String(), "s3cr3t") {
				t.Error("the token is in the log")
			}
		})
	}
}

func TestReleaseAPIs(t *testing.T) {
	for base, want := range map[string][]string{
		"https://github.com/o/h/releases/download":           {"https://api.github.com/repos/o/h/releases"},
		"https://www.github.com/o/h/releases/download":       {"https://api.github.com/repos/o/h/releases"},
		"https://git.example.com/o/h/releases/download":      {"https://git.example.com/api/v1/repos/o/h/releases", "https://git.example.com/api/v3/repos/o/h/releases"},
		"https://example.com:3000/git/o/h/releases/download": {"https://example.com:3000/git/api/v1/repos/o/h/releases", "https://example.com:3000/git/api/v3/repos/o/h/releases"},
		"https://example.com/releases/download":              nil,
		"https://example.com/h/releases/download":            nil,
	} {
		got, err := releaseAPIs(base)
		if !slices.Equal(got, want) || (err == nil) != (want != nil) {
			t.Errorf("%s: %v, %v; want %v", base, got, err, want)
		}
	}
}

// A static mirror gives the same page for every number, and a broken host never ends.
func TestTheReleaseListEnds(t *testing.T) {
	calls, endless := 0, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		tag := "v1.0.0"
		if endless {
			tag = fmt.Sprintf("v1.0.%d", calls)
		}
		_, _ = fmt.Fprintf(w, "[%s]", listed(tag, time.Hour, ""))
	}))
	defer srv.Close()
	host := releaseSums{base: srv.URL + "/o/h/releases/download", client: srv.Client(), log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if list, err := host.listReleases(context.Background(), srv.URL); err != nil || len(list) != 1 || calls != 2 {
		t.Errorf("a static list: %d releases in %d calls, %v", len(list), calls, err)
	}
	endless = true
	if _, err := host.listReleases(context.Background(), srv.URL); err == nil || !strings.Contains(err.Error(), "more than 100 pages") {
		t.Errorf("an endless list: %v", err)
	}
}
