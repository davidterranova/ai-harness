package makefile

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// inImageCheckout is a linked git worktree that holds what `make in-image` reads of this repository, with
// an untracked Claude settings file and an uncommitted change to tracked.txt.
func inImageCheckout(t *testing.T) string {
	t.Helper()
	main, dir := t.TempDir(), filepath.Join(t.TempDir(), "linked")
	for _, name := range []string{"Makefile", "internal/claudeit/clean-copy.sh", "internal/sandbox/container-options"} {
		b, err := os.ReadFile(filepath.Join("..", "..", name))
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, main, name, string(b))
	}
	writeFile(t, main, "tracked.txt", "old\n")
	runIn(t, main, "git", "init", "-q")
	runIn(t, main, "git", "add", ".")
	runIn(t, main, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--no-gpg-sign", "-m", "initial")
	runIn(t, main, "git", "worktree", "add", "-q", "-b", "other", dir)
	writeFile(t, dir, "tracked.txt", "new\n")
	writeFile(t, dir, ".claude/settings.json", `{"hooks":{}}`)
	return dir
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runIn(t *testing.T, dir, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return string(out)
}

// fakeDocker puts a docker on PATH that saves its arguments, one per line, and its standard input in the
// directory it returns, and exits with status.
func fakeDocker(t *testing.T, status string) string {
	t.Helper()
	bin, rec := t.TempDir(), t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + rec + "/args'\ncat > '" + rec + "/stdin'\nexit " + status + "\n"
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return rec
}

// AC-7 of #612, FR-6, EC-1, EC-2, EC-4: `make in-image` gives the container a copy of the tracked files on
// its standard input, with no mount, and the container's own steps make a working git repository of it. The
// container cannot skip the tests that need the sandbox (FR-7), and gets the credential by name (NFR-2).
func TestInImageGivesACleanCopy(t *testing.T) {
	const secret = "sk-ant-oat01-not-a-real-token"
	for _, run := range []string{"test-claude-it", "eval"} {
		t.Run(run, func(t *testing.T) {
			t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", secret)
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			rec := fakeDocker(t, "0")
			src := inImageCheckout(t)
			before := runIn(t, src, "git", "status", "--porcelain")
			out, err := runMake(t, "-C", src, "in-image", "RUN="+run)
			if err != nil {
				t.Fatalf("make in-image: %v\n%s", err, out)
			}
			b, err := os.ReadFile(filepath.Join(rec, "args"))
			if err != nil {
				t.Fatal(err)
			}
			args := strings.Split(strings.TrimSpace(string(b)), "\n")
			for _, a := range args {
				if a == "-v" || strings.HasPrefix(a, "--volume") || strings.HasPrefix(a, "--mount") || strings.Contains(a, src) {
					t.Errorf("docker mounts or names the checkout: %q", args)
				}
			}
			for _, w := range []string{"-i", "HARNESS_SANDBOX_REQUIRED=1", "CLAUDE_CODE_OAUTH_TOKEN"} {
				if !slices.Contains(args, w) {
					t.Errorf("docker's arguments lack %s: %q", w, args)
				}
			}
			if strings.Contains(string(b), secret) || strings.Contains(out, secret) {
				t.Error("make in-image shows the credential's value")
			}

			// The container's script, run here in another directory than /work and up to its make.
			i := slices.Index(args, "-ec")
			if i < 0 || i+3 != len(args)-1 || args[i+3] != run {
				t.Fatalf("docker does not run sh -ec <script> sh %s: %q", run, args)
			}
			script, _, ok := strings.Cut(args[i+1], ` && make "$1"`)
			if !ok || !strings.Contains(script, "/work") {
				t.Fatalf("the container's script is %q", args[i+1])
			}
			work := filepath.Join(t.TempDir(), "work")
			stdin, err := os.Open(filepath.Join(rec, "stdin"))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = stdin.Close() }()
			cmd := exec.Command("sh", "-ec", strings.ReplaceAll(script, "/work", work))
			cmd.Stdin = stdin
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("the container's script: %v\n%s", err, out)
			}
			if st := runIn(t, work, "git", "status", "--porcelain"); st != "" {
				t.Errorf("git status in the copy = %q, want it clean", st)
			}
			if got, err := os.ReadFile(filepath.Join(work, "tracked.txt")); err != nil || string(got) != "new\n" {
				t.Errorf("tracked.txt = %q, %v; want the working tree's content", got, err)
			}
			if _, err := os.Lstat(filepath.Join(work, ".claude")); !os.IsNotExist(err) {
				t.Errorf("the copy holds the untracked .claude (%v)", err)
			}
			if after := runIn(t, src, "git", "status", "--porcelain"); after != before {
				t.Errorf("git status of the checkout = %q, was %q", after, before)
			}
			if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
				t.Errorf("make in-image left %v in the temporary directory (%v)", left, err)
			}
		})
	}
}

// AC-8 of #612, TD-6: a failure in the container, or to make the tar, fails the target.
func TestInImageFails(t *testing.T) {
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "sk-ant-oat01-x")
	t.Run("the container fails", func(t *testing.T) {
		fakeDocker(t, "3")
		if out, err := runMake(t, "-C", inImageCheckout(t), "in-image", "RUN=test-claude-it"); err == nil {
			t.Errorf("make in-image succeeded:\n%s", out)
		}
	})
	t.Run("no tar", func(t *testing.T) {
		rec := fakeDocker(t, "0")
		src := inImageCheckout(t)
		if err := os.Remove(filepath.Join(src, ".git")); err != nil {
			t.Fatal(err)
		}
		out, err := runMake(t, "-C", src, "in-image", "RUN=test-claude-it")
		if err == nil || !strings.Contains(out, "not a git repository") {
			t.Errorf("make in-image outside a git repository: %v, want git's cause:\n%s", err, out)
		}
		if _, err := os.Stat(filepath.Join(rec, "args")); !os.IsNotExist(err) {
			t.Errorf("docker ran without a tar (%v)", err)
		}
	})
}
