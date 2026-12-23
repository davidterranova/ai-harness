// Package imagesize tests image/size-check.sh and the budget file it reads, and
// .gitea/scripts/pull-base.sh, which pulls the base images it compares with, with fake dockers.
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

// noBases leaves SIZE_BASES empty, as `make size` does.
const noBases = "\x00"

// noHistory, as the sizes of an image, leaves out its .sizes file: its history cannot be read.
const noHistory = "\x00"

// run executes size-check.sh with the given budgets file content, results file content (noBases for
// none; "\x01" for a SIZE_BASES that names a missing file) and images (name -> image).
func run(t *testing.T, budgets, bases string, images map[string]image, args ...string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(fakeDocker), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, img := range images {
		for ext, content := range map[string]string{".arch": img.arch + "\n", ".sizes": img.sizes} {
			if content == noHistory {
				continue
			}
			if err := os.WriteFile(filepath.Join(dir, name+ext), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	budgetFile := filepath.Join(dir, "size-budgets")
	if err := os.WriteFile(budgetFile, []byte(budgets), 0o644); err != nil {
		t.Fatal(err)
	}
	basesFile := ""
	switch bases {
	case noBases:
	case "\x01":
		basesFile = filepath.Join(dir, "missing")
	default:
		basesFile = filepath.Join(dir, "size-bases")
		if err := os.WriteFile(basesFile, []byte(bases), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("sh", append([]string{filepath.Join("..", "..", "image", "size-check.sh")}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"SIZE_BUDGETS="+budgetFile, "SIZE_BASES="+basesFile)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestSizeCheck(t *testing.T) {
	// The ceilings and the growth limit of image/size-budgets.
	const budgets = "# comment\nbase/amd64 67108864\nbase/arm64 67108864\ngo/amd64 1073741824\ngrowth 5242880\n"
	const main = "reg/harness-runner:main@sha256:aa"
	const mainGo = "reg/harness-runner:main-go@sha256:bb"
	imgs := map[string]image{
		"base-main":     {arch: "amd64", sizes: "42000000\n700000\n0\n"}, // 42 700 000
		"base-pr":       {arch: "amd64", sizes: "43000000\n100000\n"},    // 43 100 000
		"base-2mib":     {arch: "amd64", sizes: "42700000\n2097152\n"},
		"base-smaller":  {arch: "amd64", sizes: "41651424\n"},
		"base-at-limit": {arch: "amd64", sizes: "42700000\n5242880\n"},
		"base-6mib":     {arch: "amd64", sizes: "42700000\n6291456\n"},
		"base-over":     {arch: "amd64", sizes: "67108865\n"},
		"base-big-main": {arch: "amd64", sizes: "65000000\n"},
		"base-arm":      {arch: "arm64", sizes: "42000000\n"},
		"go-main":       {arch: "amd64", sizes: "800000000\n"},
		"go-pr":         {arch: "amd64", sizes: "800000000\n20971520\n"},
		"go-ok":         {arch: "amd64", sizes: "1073741824\n"},
		"go-arm":        {arch: "arm64", sizes: "10\n"},
		"base-bad-b":    {arch: "amd64", sizes: "1\n"},
		"no-history":    {arch: "arm64", sizes: noHistory},
	}
	tests := []struct {
		name    string
		budgets string
		bases   string
		args    []string
		fail    bool
		want    []string // each must appear in the output
		notWant []string // none may appear in the output
	}{
		{
			name:  "AC-1 AC-2 growth within the limit passes and logs the base, both sizes and the growth",
			bases: "base ok base-main " + main + "\n",
			args:  []string{"base=base-pr"},
			want: []string{
				"base/amd64 is 43100000 bytes, within its ceiling of 67108864 bytes",
				"base/amd64 grew by 400000 bytes, within the growth limit of 5242880 bytes: the image is 43100000 bytes, its base image " + main + " is 42700000 bytes",
			},
		},
		{
			name:  "AC-3 growth over the limit fails and says this change grew the image",
			bases: "go ok go-main " + mainGo + "\n",
			args:  []string{"go=go-pr"},
			fail:  true,
			want: []string{
				"this change grew go/amd64 by 20971520 bytes, over the growth limit of 5242880 bytes",
				"the image is 820971520 bytes, its base image " + mainGo + " is 800000000 bytes",
				"raise 'growth' in", "size-budgets",
			},
		},
		{
			name:  "AC-4 over the ceiling and within the growth limit fails: the ceiling was reached",
			bases: "base ok base-big-main " + main + "\n",
			args:  []string{"base=base-over"},
			fail:  true,
			want: []string{
				"base/amd64 is 67108865 bytes, over its ceiling of 67108864 bytes: the ceiling was reached",
				"raise the ceiling in", "size-budgets", "only on purpose",
				"base/amd64 grew by 2108865 bytes, within",
			},
		},
		{
			name:  "AC-5 two images each 2 MiB over the same base pass",
			bases: "base ok base-main " + main + "\n",
			args:  []string{"base=base-2mib", "base=base-2mib"},
			want:  []string{"base/amd64 grew by 2097152 bytes, within"},
		},
		{
			name:  "AC-9 a skip line: ceiling only, with the reason",
			bases: "base skip the anonymous pull of reg/harness-runner:main failed and PACKAGES_READ_TOKEN is not set\n",
			args:  []string{"base=base-pr"},
			want: []string{
				"within its ceiling",
				"base/amd64: growth not checked: the anonymous pull of reg/harness-runner:main failed and PACKAGES_READ_TOKEN is not set",
			},
		},
		{
			name:  "AC-10 a refused token: ceiling only, with the reason",
			bases: "base skip the anonymous pull of reg/harness-runner:main failed and the read-only token was refused\n",
			args:  []string{"base=base-pr"},
			want:  []string{"growth not checked: the anonymous pull of reg/harness-runner:main failed and the read-only token was refused"},
		},
		{
			name:  "AC-11 no base image for the architecture: ceiling only",
			bases: "base skip no base image for amd64 in reg/harness-runner:main\n",
			args:  []string{"base=base-pr"},
			want:  []string{"growth not checked: no base image for amd64 in reg/harness-runner:main"},
		},
		{
			name:  "AC-12 a base of another architecture: ceiling only, with why",
			bases: "base ok base-arm " + main + "\n",
			args:  []string{"base=base-pr"},
			want:  []string{"within its ceiling", "growth not checked: the base image " + main + " is arm64, not amd64"},
		},
		{
			name:  "a base that cannot be measured: ceiling only",
			bases: "base ok gone " + main + "\n",
			args:  []string{"base=base-pr"},
			want:  []string{"growth not checked: cannot measure the base image " + main + " (gone)"},
		},
		{
			name:  "AC-15 a smaller image passes with a negative growth",
			bases: "base ok base-main " + main + "\n",
			args:  []string{"base=base-smaller"},
			want:  []string{"base/amd64 grew by -1048576 bytes, within"},
		},
		{
			name:  "AC-16 a growth of exactly the limit passes",
			bases: "base ok base-main " + main + "\n",
			args:  []string{"base=base-at-limit"},
			want:  []string{"base/amd64 grew by 5242880 bytes, within"},
		},
		{
			// :main lags 3 MiB behind the merge base and the change adds 3 MiB: the growth is
			// measured against :main as pulled, and the log names it.
			name:  "AC-17 growth is measured against the pulled :main",
			bases: "base ok base-main " + main + "\n",
			args:  []string{"base=base-6mib"},
			fail:  true,
			want:  []string{"this change grew base/amd64 by 6291456 bytes", "its base image " + main + " is 42700000 bytes"},
		},
		{
			name:    "AC-18 a missing growth limit fails and names the file",
			budgets: "base/amd64 67108864\n",
			args:    []string{"base=base-pr"},
			fail:    true,
			want:    []string{"size-budgets needs exactly one line 'growth <bytes>'", "found: none"},
		},
		{
			name:    "AC-18 a growth limit that is not a number fails and names the file",
			budgets: "base/amd64 67108864\ngrowth 5MiB\n",
			args:    []string{"base=base-pr"},
			fail:    true,
			want:    []string{"size-budgets needs exactly one line 'growth <bytes>'", "found: 5MiB"},
		},
		{
			name:    "two growth limits fail",
			budgets: "base/amd64 67108864\ngrowth 1\ngrowth 2\n",
			args:    []string{"base=base-pr"},
			fail:    true,
			want:    []string{"found: 1, 2"},
		},
		{
			name:  "AC-19 both failures of one image and the passing line of another",
			bases: "base ok base-main " + main + "\ngo ok go-main " + mainGo + "\n",
			args:  []string{"base=base-over", "go=go-main"},
			fail:  true,
			want: []string{
				"base/amd64 is 67108865 bytes, over its ceiling",
				"this change grew base/amd64 by 24408865 bytes",
				"go/amd64 is 800000000 bytes, within its ceiling",
				"go/amd64 grew by 0 bytes, within",
			},
		},
		{
			name:  "AC-23 without SIZE_BASES only the ceiling is checked",
			bases: noBases,
			args:  []string{"base=base-pr"},
			want:  []string{"within its ceiling", "growth not checked: it is checked on pull requests to main only"},
		},
		{
			name:  "SIZE_BASES naming a missing file: ceiling only",
			bases: "\x01",
			args:  []string{"base=base-pr"},
			want:  []string{"within its ceiling", "growth not checked: the base image step left no result"},
		},
		{
			name:  "SIZE_BASES without the target's line: ceiling only",
			bases: "go ok go-main " + mainGo + "\n",
			args:  []string{"base=base-pr"},
			want:  []string{"base/amd64: growth not checked: the base image step left no result"},
		},
		{
			name:  "exactly the ceiling passes",
			bases: noBases,
			args:  []string{"go=go-ok"},
			want:  []string{"go/amd64 is 1073741824 bytes, within its ceiling of 1073741824 bytes"},
		},
		{
			name:  "each architecture has its own ceiling",
			bases: noBases,
			args:  []string{"base=base-arm"},
			want:  []string{"base/arm64 is 42000000 bytes, within its ceiling of 67108864 bytes"},
		},
		{
			name:  "AC-20 a missing ceiling fails and names it",
			bases: noBases,
			args:  []string{"go=go-arm"},
			fail:  true,
			want:  []string{"go/arm64", "has no ceiling", "add a line 'go/arm64 <bytes>'"},
		},
		{
			name:  "every image is reported before the failure",
			bases: noBases,
			args:  []string{"base=base-over", "go=go-ok", "go=go-arm"},
			fail:  true,
			want:  []string{"base/amd64 is 67108865 bytes, over", "go/amd64 is 1073741824 bytes, within", "go/arm64 is 10 bytes and has no ceiling"},
		},
		{
			name:    "a ceiling that is not a number fails",
			budgets: "base/amd64 1MB\ngrowth 5242880\n",
			bases:   noBases,
			args:    []string{"base=base-bad-b"},
			fail:    true,
			want:    []string{"not a number of bytes"},
		},
		{
			name:  "AC-20 an image that cannot be inspected fails",
			bases: noBases,
			args:  []string{"base=missing"},
			fail:  true,
			want:  []string{"cannot inspect missing"},
		},
		{
			name:  "an image whose history cannot be read fails and names its architecture",
			bases: noBases,
			args:  []string{"base=no-history"},
			fail:  true,
			want:  []string{"cannot read the history of no-history (base/arm64)"},
		},
		{
			name:  "AC-20 an argument without a target fails",
			bases: noBases,
			args:  []string{"base-ok"},
			fail:  true,
			want:  []string{"bad argument"},
		},
		{
			name:  "no argument is a usage error",
			bases: noBases,
			fail:  true,
			want:  []string{"usage"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := budgets
			if tc.budgets != "" {
				b = tc.budgets
			}
			out, err := run(t, b, tc.bases, imgs, tc.args...)
			if (err != nil) != tc.fail {
				t.Errorf("err = %v, want failure %v:\n%s", err, tc.fail, out)
			}
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("output does not contain %q:\n%s", w, out)
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(out, w) {
					t.Errorf("output contains %q:\n%s", w, out)
				}
			}
		})
	}
}

// TestBudgetFileHoldsTheFourTargets checks that image/size-budgets has one numeric ceiling for each
// target and architecture the image workflow builds, and one numeric growth limit.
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
			t.Errorf("bad line %q, want '<target>/<arch> <bytes>' or 'growth <bytes>'", line)
			continue
		}
		if _, dup := got[f[0]]; dup {
			t.Errorf("%s is given twice", f[0])
		}
		got[f[0]] = f[1]
	}
	for _, key := range []string{"base/amd64", "base/arm64", "go/amd64", "go/arm64", "growth"} {
		v, ok := got[key]
		if !ok {
			t.Errorf("no line for %s", key)
			continue
		}
		if v == "" || strings.Trim(v, "0123456789") != "" {
			t.Errorf("%s is not a number of bytes: %s", key, v)
		}
		delete(got, key)
	}
	for key := range got {
		t.Errorf("a line for %s, which is neither a built target nor the growth limit", key)
	}
}
