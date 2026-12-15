package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func repoFile(t *testing.T, elems ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{"..", ".."}, elems...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The Claude Code CLI version has one source, cli.version of harness/claude.yaml (AC4): the image
// build takes it from there and the Dockerfile keeps no copy of it.
func TestClaudeVersionHasOneSource(t *testing.T) {
	needTools(t)
	m := regexp.MustCompile(`(?m)^cli:\n(?:[ #].*\n)*?  version: (\S+)`).FindStringSubmatch(repoFile(t, "harness", "claude.yaml"))
	if m == nil {
		t.Fatal("harness/claude.yaml has no cli.version")
	}
	pinned := m[1]

	out, err := exec.Command("sh", filepath.Join("..", "..", "image", "claude-version.sh")).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != pinned {
		t.Errorf("image/claude-version.sh = %q, %v, want %q", out, err, pinned)
	}

	dockerfile := repoFile(t, "image", "Dockerfile")
	if !regexp.MustCompile(`(?m)^ARG CLAUDE_CODE_VERSION$`).MatchString(dockerfile) {
		t.Error("image/Dockerfile must declare `ARG CLAUDE_CODE_VERSION` with no default: the version comes from claude.yaml")
	}
	if strings.Contains(dockerfile, pinned) {
		t.Errorf("image/Dockerfile spells the pinned version %s: it must come from the build argument", pinned)
	}

	imageYAML := repoFile(t, ".gitea", "workflows", "image.yaml")
	builds := regexp.MustCompile(`(?m)^\s*docker build .*$`).FindAllString(imageYAML, -1)
	if len(builds) != 2 {
		t.Fatalf("image.yaml has %d docker build commands, want 2 (base and go)", len(builds))
	}
	for _, b := range builds {
		if !strings.Contains(b, `--build-arg CLAUDE_CODE_VERSION="$claude_version"`) {
			t.Errorf("image.yaml builds without the pinned version: %s", strings.TrimSpace(b))
		}
	}
	if !strings.Contains(imageYAML, "claude_version=$(sh image/claude-version.sh)") {
		t.Error("image.yaml does not read the version with image/claude-version.sh")
	}
}

func TestClaudeVersionScript(t *testing.T) {
	needTools(t)
	script := filepath.Join("..", "..", "image", "claude-version.sh")
	cases := []struct {
		name, yaml, want, wantErr string
	}{
		{name: "plain", yaml: "auth: {}\ncli:\n  version: 1.2.3\nmodels: {}\n", want: "1.2.3"},
		{name: "comments and quotes", yaml: "# c\ncli:\n  # why\n  version: \"1.2.3\"   # bump\nmodels:\n  version: 9.9.9\n", want: "1.2.3"},
		{name: "not in cli", yaml: "models:\n  version: 9.9.9\n", wantErr: "no cli.version"},
		{name: "not a version", yaml: "cli:\n  version: latest\n", wantErr: "no cli.version"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "claude.yaml")
			write(t, file, c.yaml)
			cmd := exec.Command("sh", script)
			cmd.Env = append(os.Environ(), "CLAUDE_YAML="+file)
			out, err := cmd.CombinedOutput()
			if c.wantErr != "" {
				if err == nil || !strings.Contains(string(out), c.wantErr) {
					t.Fatalf("err = %v, want %q in:\n%s", err, c.wantErr, out)
				}
				return
			}
			if err != nil || strings.TrimSpace(string(out)) != c.want {
				t.Fatalf("err = %v, out = %q, want %q", err, out, c.want)
			}
		})
	}
}
