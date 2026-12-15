// Package imagesize tests image/size-check.sh and the budget file it reads, with a fake docker.
package imagesize

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDocker answers `docker image inspect` and `docker history` from files named after the image:
// <image>.arch and <image>.sizes in the directory of the fake. An image without them fails.
const fakeDocker = `#!/bin/sh
for image; do :; done
dir=$(dirname "$0")
case "$1 $2" in
  "image inspect") cat "$dir/$image.arch" ;;
  "history --human=false") cat "$dir/$image.sizes" ;;
  *) echo "fake docker: unexpected $*" >&2; exit 2 ;;
esac
`

type image struct {
	arch  string
	sizes string // one layer size per line, in bytes
}

// run executes size-check.sh with the given budgets file content and images (name -> image).
func run(t *testing.T, budgets string, images map[string]image, args ...string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fakeDocker), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, img := range images {
		for ext, content := range map[string]string{".arch": img.arch + "\n", ".sizes": img.sizes} {
			if err := os.WriteFile(filepath.Join(dir, name+ext), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	budgetFile := filepath.Join(dir, "size-budgets")
	if err := os.WriteFile(budgetFile, []byte(budgets), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", append([]string{filepath.Join("..", "..", "image", "size-check.sh")}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"), "SIZE_BUDGETS="+budgetFile)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestSizeCheck(t *testing.T) {
	const budgets = "# comment\nbase/amd64 1000\nbase/arm64 2000\ngo/amd64 5000\n"
	imgs := map[string]image{
		"base-ok":    {arch: "amd64", sizes: "400\n500\n0\n"},
		"base-over":  {arch: "amd64", sizes: "600\n500\n"},
		"base-arm":   {arch: "arm64", sizes: "1500\n"},
		"go-arm":     {arch: "arm64", sizes: "10\n"},
		"go-ok":      {arch: "amd64", sizes: "5000\n"},
		"base-bad-b": {arch: "amd64", sizes: "1\n"},
	}
	tests := []struct {
		name    string
		budgets string
		args    []string
		fail    bool
		want    []string // each must appear in the output
	}{
		{
			name: "within budget logs size and budget",
			args: []string{"base=base-ok"},
			want: []string{"base/amd64 is 900 bytes, within its budget of 1000 bytes"},
		},
		{
			name: "exactly the budget passes",
			args: []string{"go=go-ok"},
			want: []string{"go/amd64 is 5000 bytes, within its budget of 5000 bytes"},
		},
		{
			name: "over budget names target, arch, size, budget and the file",
			args: []string{"base=base-over"},
			fail: true,
			want: []string{"base/amd64 is 1100 bytes, over its budget of 1000 bytes", "size-budgets"},
		},
		{
			name: "a missing budget fails and names it",
			args: []string{"go=go-arm"},
			fail: true,
			want: []string{"go/arm64", "has no budget", "add a line 'go/arm64 <bytes>'"},
		},
		{
			name: "each architecture has its own budget",
			args: []string{"base=base-arm"},
			want: []string{"base/arm64 is 1500 bytes, within its budget of 2000 bytes"},
		},
		{
			name: "every image is reported before the failure",
			args: []string{"base=base-over", "go=go-ok", "go=go-arm"},
			fail: true,
			want: []string{"base/amd64 is 1100 bytes, over", "go/amd64 is 5000 bytes, within", "go/arm64 is 10 bytes and has no budget"},
		},
		{
			name:    "a budget that is not a number fails",
			budgets: "base/amd64 1MB\n",
			args:    []string{"base=base-bad-b"},
			fail:    true,
			want:    []string{"not a number of bytes"},
		},
		{
			name: "an image that cannot be inspected fails",
			args: []string{"base=missing"},
			fail: true,
			want: []string{"cannot inspect missing"},
		},
		{
			name: "an argument without a target fails",
			args: []string{"base-ok"},
			fail: true,
			want: []string{"bad argument"},
		},
		{
			name: "no argument is a usage error",
			fail: true,
			want: []string{"usage"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := budgets
			if tc.budgets != "" {
				b = tc.budgets
			}
			out, err := run(t, b, imgs, tc.args...)
			if (err != nil) != tc.fail {
				t.Errorf("err = %v, want failure %v:\n%s", err, tc.fail, out)
			}
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("output does not contain %q:\n%s", w, out)
				}
			}
		})
	}
}

// TestBudgetFileHoldsTheFourTargets checks that image/size-budgets has one numeric budget for each
// target and architecture the image workflow builds.
func TestBudgetFileHoldsTheFourTargets(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "image", "size-budgets"))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		if len(f) != 2 {
			t.Errorf("bad line %q, want '<target>/<arch> <bytes>'", line)
			continue
		}
		if _, dup := got[f[0]]; dup {
			t.Errorf("%s has two budgets", f[0])
		}
		got[f[0]] = f[1]
	}
	for _, key := range []string{"base/amd64", "base/arm64", "go/amd64", "go/arm64"} {
		v, ok := got[key]
		if !ok {
			t.Errorf("no budget for %s", key)
			continue
		}
		if strings.Trim(v, "0123456789") != "" {
			t.Errorf("budget of %s is not a number of bytes: %s", key, v)
		}
		delete(got, key)
	}
	for key := range got {
		t.Errorf("budget for %s, which is not built", key)
	}
}
