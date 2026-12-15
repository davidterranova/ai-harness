package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
)

const sumsFile = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef  harness_v0.14.0_linux_amd64.tar.gz\n" +
	"fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210  install.sh\n"

func TestDownloadTokenChoice(t *testing.T) {
	tests := map[string]struct {
		env        map[string]string // FORGE_URL and FORGE_TOKEN are the forge's
		base       string
		wantToken  string
		wantSource string
	}{
		"the download token first": {
			map[string]string{"HARNESS_DOWNLOAD_TOKEN": " dl ", "FORGE_TOKEN": "forge", "FORGE_URL": "https://git.example"},
			"https://git.example/o/r/releases/download", "dl", tokenFromDownload,
		},
		"the forge token on the forge's host": {
			map[string]string{"FORGE_TOKEN": "forge", "FORGE_URL": "https://git.example"},
			"https://git.example/o/r/releases/download", "forge", tokenFromForge,
		},
		"the host's case does not matter": {
			map[string]string{"FORGE_TOKEN": "forge", "FORGE_URL": "https://GIT.example"},
			"https://git.example/o/r/releases/download", "forge", tokenFromForge,
		},
		"never the forge token to another host": {
			map[string]string{"FORGE_TOKEN": "forge", "FORGE_URL": "https://github.com"},
			"https://git.example/o/r/releases/download", "", tokenNone,
		},
		"no forge url, no forge token sent": {
			map[string]string{"FORGE_TOKEN": "forge"},
			"https://git.example/o/r/releases/download", "", tokenNone,
		},
		"a mirror is another host": {
			map[string]string{"FORGE_TOKEN": "forge", "FORGE_URL": "https://git.example"},
			"https://mirror.example/releases", "", tokenNone,
		},
		"nothing": {nil, onboard.DefaultDownloadURL, "", tokenNone},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			token, source := downloadToken(envOf(tc.env), tc.env["FORGE_URL"], tc.env["FORGE_TOKEN"], tc.base)
			if token != tc.wantToken || source != tc.wantSource {
				t.Fatalf("downloadToken = %q from %s, want %q from %s", token, source, tc.wantToken, tc.wantSource)
			}
		})
	}
}

// release serves a checksum file and records the Authorization header of each request.
type release struct {
	mu   sync.Mutex
	auth []string
	path []string
	h    http.HandlerFunc
}

func (r *release) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	r.auth = append(r.auth, req.Header.Get("Authorization"))
	r.path = append(r.path, req.URL.Path)
	r.mu.Unlock()
	r.h(w, req)
}

func sumsFor(t *testing.T, srv *httptest.Server, env map[string]string) releaseSums {
	t.Helper()
	env["HARNESS_DOWNLOAD_URL"] = srv.URL + "/dl/"
	return newReleaseSums(envOf(env), forge.Config{URL: env["FORGE_URL"], Token: env["FORGE_TOKEN"]}, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestReleaseSumsAreTheDigestOfTheChecksumFile(t *testing.T) {
	rel := &release{h: func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, sumsFile) }}
	srv := httptest.NewServer(rel)
	defer srv.Close()
	got, err := sumsFor(t, srv, map[string]string{}).SumsSHA256(context.Background(), "v0.14.0")
	if err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256([]byte(sumsFile))
	if got != hex.EncodeToString(want[:]) {
		t.Fatalf("digest = %s", got)
	}
	if rel.path[0] != "/dl/v0.14.0/harness_v0.14.0_checksums.txt" {
		t.Errorf("fetched %s (a trailing slash of the base must not double)", rel.path[0])
	}
	if rel.auth[0] != "" {
		t.Errorf("a token was sent although none is set: %q", rel.auth[0])
	}
}

func TestReleaseSumsSendTheTokenAndNeverNameIt(t *testing.T) {
	const secret = "s3cr3t-download-token"
	tests := map[string]struct {
		status    int
		body      string
		wantErr   string
		wantNoErr bool
	}{
		"ok":                      {http.StatusOK, sumsFile, "", true},
		"not found":               {http.StatusNotFound, "no", "404 Not Found", false},
		"forbidden":               {http.StatusForbidden, "no", "403 Forbidden", false},
		"a login page with a 200": {http.StatusOK, "<html><form>Sign in</form></html>", "not a checksum file", false},
		"an empty answer":         {http.StatusOK, "", "not a checksum file", false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			rel := &release{h: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}}
			srv := httptest.NewServer(rel)
			defer srv.Close()
			_, err := sumsFor(t, srv, map[string]string{"HARNESS_DOWNLOAD_TOKEN": secret}).SumsSHA256(context.Background(), "v0.14.0")
			if rel.auth[0] != "token "+secret {
				t.Errorf("Authorization = %q", rel.auth[0])
			}
			if tc.wantNoErr {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) || !strings.Contains(err.Error(), "/dl/v0.14.0/harness_v0.14.0_checksums.txt") {
				t.Fatalf("err = %v, want the URL and %q", err, tc.wantErr)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("the token is in the error: %v", err)
			}
			if !strings.Contains(err.Error(), "HARNESS_DOWNLOAD_TOKEN") {
				t.Errorf("the error does not say which token was sent: %v", err)
			}
		})
	}
}

func TestReleaseSumsAnUnreachableHostNamesTheURL(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	rs := sumsFor(t, srv, map[string]string{"HARNESS_DOWNLOAD_TOKEN": "tok-secret"})
	srv.Close()
	_, err := rs.SumsSHA256(context.Background(), "v0.14.0")
	if err == nil || !strings.Contains(err.Error(), "/dl/v0.14.0/harness_v0.14.0_checksums.txt") || strings.Contains(err.Error(), "tok-secret") {
		t.Fatalf("err = %v", err)
	}
}

func TestReleaseSumsHintAtSignInWhenNoTokenIsSet(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	_, err := sumsFor(t, srv, map[string]string{}).SumsSHA256(context.Background(), "v0.14.0")
	if err == nil || !strings.Contains(err.Error(), "set HARNESS_DOWNLOAD_TOKEN") {
		t.Fatalf("err = %v", err)
	}
}

func TestReleaseSumsUseTheForgeTokenOnTheForgesHost(t *testing.T) {
	rel := &release{h: func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, sumsFile) }}
	srv := httptest.NewServer(rel)
	defer srv.Close()
	// The forge and the release host are the same server here.
	if _, err := sumsFor(t, srv, map[string]string{"FORGE_URL": srv.URL, "FORGE_TOKEN": "forge-secret"}).SumsSHA256(context.Background(), "v0.14.0"); err != nil {
		t.Fatal(err)
	}
	if rel.auth[0] != "token forge-secret" {
		t.Errorf("Authorization = %q, want the forge token", rel.auth[0])
	}
}
