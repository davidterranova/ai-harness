package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
)

func TestNewRelease(t *testing.T) {
	const project = "workflows: { default: feature, enabled: { feature: latest } }\n"
	tests := map[string]struct {
		project  string
		base     string // of HARNESS_DOWNLOAD_URL, after the host
		status   int
		location string
		want     string
		wantErr  string
	}{
		"newer":               {project, "/o/h/releases/download", http.StatusSeeOther, "/o/h/releases/tag/v99.0.0", "v99.0.0\n", ""},
		"newer, absolute URL": {project, "/o/h/releases/download/", http.StatusFound, "https://dl.test/o/h/releases/tag/v99.0.0", "v99.0.0\n", ""},
		"the same":            {project, "/o/h/releases/download", http.StatusSeeOther, "/o/h/releases/tag/" + Version, "", ""},
		"older":               {project, "/o/h/releases/download", http.StatusSeeOther, "/o/h/releases/tag/" + onboard.InstallSince, "", ""},
		"off":                 {project + "upgrades: off\n", "/o/h/releases/download", http.StatusInternalServerError, "", "", ""},
		"a sign-in page":      {project, "/o/h/releases/download", http.StatusSeeOther, "/user/login", "", "not to a release"},
		"not a release tag":   {project, "/o/h/releases/download", http.StatusSeeOther, "/o/h/releases/tag/nightly", "", "not to a release"},
		"no release":          {project, "/o/h/releases/download", http.StatusNotFound, "", "", "404 Not Found"},
		"another layout":      {project, "/mirror", http.StatusOK, "", "", "does not end in /download"},
		"a broken file":       {"upgrades: maybe\n", "/o/h/releases/download", http.StatusOK, "", "", "upgrades: must be propose, auto or off"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/repos/o/r":
					_, _ = fmt.Fprint(w, `{"default_branch":"main","full_name":"o/r"}`)
				case "/api/v1/repos/o/r/contents/.ai-harness/project.yaml":
					_, _ = fmt.Fprintf(w, `{"type":"file","sha":"x","content":%q}`, base64.StdEncoding.EncodeToString([]byte(tc.project)))
				case "/o/h/releases/latest":
					if tc.location != "" {
						w.Header().Set("Location", tc.location)
					}
					w.WriteHeader(tc.status)
				default:
					t.Errorf("read %s", r.URL.Path)
				}
			}))
			defer srv.Close()
			env := map[string]string{"FORGE_KIND": "gitea", "FORGE_URL": srv.URL, "FORGE_TOKEN": "s3cr3t", "FORGE_REPO": "o/r", "HARNESS_DOWNLOAD_URL": srv.URL + tc.base}
			var out, log bytes.Buffer
			err := runNewRelease(context.Background(), nil, &out, &log, envOf(env))
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
			if out.String() != tc.want {
				t.Errorf("printed %q, want %q (the job reads it)", out.String(), tc.want)
			}
			if strings.Contains(log.String(), "s3cr3t") {
				t.Error("the token is in the log")
			}
		})
	}
}
