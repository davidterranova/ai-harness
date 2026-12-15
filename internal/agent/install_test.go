package agent

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeInstaller is the official installer in small: it writes a claude of the version it is asked
// for, whose agent runs print the environment they got, and records each run.
const fakeInstaller = `set -e
echo "$1 token=${CLAUDE_CODE_OAUTH_TOKEN:-none}" >> "$HOME/installs"
mkdir -p "$HOME/.local/bin"
cat > "$HOME/.local/bin/claude" <<EOS
#!/bin/sh
if [ "\$1" = --version ]; then echo "$1 (Claude Code)"; exit 0; fi
printf '{"type":"result","result":"%s %s"}' "\$DISABLE_AUTOUPDATER" "\$CLAUDE_CODE_OAUTH_TOKEN"
EOS
chmod +x "$HOME/.local/bin/claude"
`

func writeClaude(t *testing.T, dir, version string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho '" + version + " (Claude Code)'\n"
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeInstaller(t *testing.T) {
	const version = "2.1.339"
	tests := []struct {
		name         string
		onPath       string // the version of a claude on the PATH, if any
		inHome       string // and of one an earlier job installed
		responses    []int  // the installer host's answers, then 200
		script       string
		wantDownload int
		wantPath     bool // the claude on the PATH is used
		wantErr      string
	}{
		{name: "nothing installed", wantDownload: 1},
		{name: "the pinned version is on the path", onPath: version, wantPath: true},
		{name: "an earlier job installed it", inHome: version},
		{name: "another version on the path is not used", onPath: "2.0.0", wantDownload: 1},
		{name: "another version in the home is replaced", inHome: "2.0.0", wantDownload: 1},
		{name: "the host fails once", responses: []int{503}, wantDownload: 2},
		{name: "the host keeps failing", responses: []int{503, 503, 503}, wantDownload: 3, wantErr: "503"},
		{name: "the installer fails", script: "echo no space left >&2; exit 3", wantDownload: 3, wantErr: "no space left"},
		{name: "the installer installs nothing", script: "exit 0", wantDownload: 1, wantErr: "does not report that version"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			home, pathDir := t.TempDir(), t.TempDir()
			if tc.onPath != "" {
				writeClaude(t, pathDir, tc.onPath)
			}
			if tc.inHome != "" {
				writeClaude(t, filepath.Join(home, ".local", "bin"), tc.inHome)
			}
			// Without the machine's own claude.
			t.Setenv("PATH", pathDir+":/usr/bin:/bin")
			script := tc.script
			if script == "" {
				script = fakeInstaller
			}
			downloads := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				downloads++
				if downloads <= len(tc.responses) {
					w.WriteHeader(tc.responses[downloads-1])
					return
				}
				_, _ = io.WriteString(w, script)
			}))
			defer srv.Close()

			i := &ClaudeInstaller{
				Version: version, URL: srv.URL, Home: home,
				Env: []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "CLAUDE_CODE_OAUTH_TOKEN=secret"},
				Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
			}
			bin, err := i.Ensure(context.Background())
			if downloads != tc.wantDownload {
				t.Errorf("%d downloads, want %d", downloads, tc.wantDownload)
			}
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			want := filepath.Join(home, ".local", "bin", "claude")
			if tc.wantPath {
				want = filepath.Join(pathDir, "claude")
			}
			if err != nil || bin != want {
				t.Fatalf("Ensure = %q, %v, want %q", bin, err, want)
			}
			if _, err := i.Ensure(context.Background()); err != nil || downloads != tc.wantDownload {
				t.Errorf("a second call downloads again: %d, %v", downloads, err)
			}
			if tc.wantDownload > 0 {
				got, err := os.ReadFile(filepath.Join(home, "installs"))
				if err != nil || string(got) != version+" token=none\n" {
					t.Errorf("the installer ran as %q (%v), want once, for %s and without the credential", got, err, version)
				}
			}
		})
	}
}

func TestClaudeCLIRunsTheInstalledVersion(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PATH", "/usr/bin:/bin")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, fakeInstaller)
	}))
	defer srv.Close()
	env := []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "CLAUDE_CODE_OAUTH_TOKEN=secret"}
	cli := &ClaudeCLI{Env: env, Auth: AuthOAuthToken, Installer: &ClaudeInstaller{
		Version: "2.1.339", URL: srv.URL, Home: home, Env: env, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}}
	res, err := cli.Run(context.Background(), Request{Agent: Agent{Name: "x", Timeout: time.Minute}, Task: "t", Dir: t.TempDir()})
	if err != nil || res.Text != "1 secret" {
		t.Fatalf("Run = %+v, %v, want the installed CLI with updates off and the credential", res, err)
	}
}
