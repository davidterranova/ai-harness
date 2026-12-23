package makefile

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
)

// versionCommit is the symbol the build stamps the commit into (#559 TD-1).
const versionCommit = "git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version.Commit"

// #559 AC-4, AC-8, TD-6: `make build` stamps the commit it is given, so the binary names the release
// followed by -dev.<commit>, the commit of HEAD by default; with an empty COMMIT it names the release
// alone. Built for real: the linker ignores -X with a wrong symbol path, which no text check sees.
func TestBuildStampsTheCommit(t *testing.T) {
	head := ""
	if _, err := exec.LookPath("git"); err == nil {
		out, err := exec.Command("git", "-C", filepath.Join("..", ".."), "rev-parse", "--short=12", "HEAD").Output()
		if err == nil {
			head = strings.TrimSpace(string(out))
		}
	}
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"a commit", []string{"COMMIT=abc123def456"}, version.Version + "-dev.abc123def456"},
		{"no commit", []string{"COMMIT="}, version.Version},
		{"the checkout's HEAD", nil, version.Version + "-dev." + head},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.args == nil && head == "" {
				t.Skip("not a git checkout")
			}
			bin := filepath.Join(t.TempDir(), "harness")
			if out, err := runMake(t, append([]string{"build", "BIN=" + bin}, tt.args...)...); err != nil {
				t.Fatalf("make build: %v\n%s", err, out)
			}
			out, err := exec.Command(bin, "version").Output()
			if err != nil {
				t.Fatalf("%s version: %v", bin, err)
			}
			if got := strings.TrimSpace(string(out)); got != tt.want {
				t.Errorf("version = %q, want %q", got, tt.want)
			}
		})
	}
}

// ldflags reads the -ldflags="…" value of a go build line.
var ldflags = regexp.MustCompile(`go build -trimpath -ldflags="([^"]*)"`)

// #559 TD-5, TD-6: the engine stage of image/Dockerfile declares HARNESS_COMMIT after the module download
// and before its go build, which takes the -ldflags of `make build` with ${HARNESS_COMMIT} for $(COMMIT).
func TestDockerfileStampsTheCommitAsMakeBuild(t *testing.T) {
	df, err := os.ReadFile(filepath.Join("..", "..", "image", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	mk, err := os.ReadFile(filepath.Join("..", "..", "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(df)
	start := strings.Index(text, "AS engine\n")
	if start < 0 {
		t.Fatal("image/Dockerfile has no engine stage")
	}
	engine := text[start:]
	if end := strings.Index(engine, "\nFROM "); end >= 0 {
		engine = engine[:end]
	}
	download, arg, build := strings.Index(engine, "RUN go mod download"), strings.Index(engine, "\nARG HARNESS_COMMIT="), strings.Index(engine, "go build")
	if download < 0 || arg <= download || build <= arg {
		t.Errorf("the engine stage does not declare ARG HARNESS_COMMIT= between the module download and go build:\n%s", engine)
	}
	d, m := ldflags.FindStringSubmatch(engine), ldflags.FindStringSubmatch(string(mk))
	if d == nil || m == nil {
		t.Fatalf("no -ldflags in the Dockerfile (%v) or the Makefile (%v)", d, m)
	}
	if want := "-s -w -X " + versionCommit + "=$(COMMIT)"; m[1] != want {
		t.Errorf("make build -ldflags = %q, want %q", m[1], want)
	}
	if got := strings.ReplaceAll(d[1], "${HARNESS_COMMIT}", "$(COMMIT)"); got != m[1] {
		t.Errorf("the Dockerfile's -ldflags %q differ from make build's %q", d[1], m[1])
	}
}

// #559 AC-15, NFR-3: the Build step of image.yaml passes the commit to both docker builds, empty on a v*
// tag, and no other new variable or secret.
func TestImageWorkflowStampsTheCommitExceptOnATag(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", ".gitea", "workflows", "image.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	step, at := imageStep(string(b), "Build")
	if at < 0 {
		t.Fatal("image.yaml has no Build step")
	}
	if !strings.Contains(step, "HARNESS_COMMIT") {
		// A change under .gitea/ reaches the branch through `/ai apply-ci` only (D13).
		t.Skip("the Build step passes no HARNESS_COMMIT yet: apply the CI handoff of #559")
	}
	for _, want := range []string{
		"refs/tags/v*) commit= ;;",
		"*) commit=$(git rev-parse --short=12 HEAD) ;;",
		`--target base --build-arg CLAUDE_CODE_VERSION="$claude_version" --build-arg HARNESS_COMMIT="$commit" -t "$LOCAL" .`,
		`--target go --build-arg CLAUDE_CODE_VERSION="$claude_version" --build-arg HARNESS_COMMIT="$commit" -t "$LOCAL-go" .`,
	} {
		if !strings.Contains(step, want) {
			t.Errorf("the Build step misses %q:\n%s", want, step)
		}
	}
	if n := strings.Count(step, "--build-arg"); n != 4 {
		t.Errorf("the Build step passes %d build arguments, want 4 (CLAUDE_CODE_VERSION and HARNESS_COMMIT, twice):\n%s", n, step)
	}
	for _, bad := range []string{"secrets.", "env:", "${{"} {
		if strings.Contains(step, bad) {
			t.Errorf("the Build step has %q:\n%s", bad, step)
		}
	}
}
