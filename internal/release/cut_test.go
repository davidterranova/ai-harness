package release

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// defaultTargets are the targets package.sh builds when TARGETS is not set.
var defaultTargets = []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64"}

// fakeGo is a go that checks it is called as package.sh must call it (go build with the release
// flags, CGO_ENABLED=0 and an -o), records GOOS/GOARCH in $FAKE/builds and writes a stub binary.
const fakeGo = `#!/bin/sh
fail() { echo "fake go: $*" >&2; exit 1; }
[ "${1:-}" = build ] || fail "want go build, got: $*"
shift
trim=; flags=; out=; pkg=
while [ $# -gt 0 ]; do
  case $1 in
    -trimpath) trim=1 ;;
    -ldflags=*) flags=${1#-ldflags=} ;;
    -o) out=${2:-}; shift ;;
    *) pkg=$1 ;;
  esac
  shift
done
[ -n "$trim" ] || fail "missing argument -trimpath"
[ "$flags" = "-s -w" ] || fail "missing argument -ldflags=-s -w (got '$flags')"
[ -n "$out" ] || fail "missing argument -o"
[ "$pkg" = ./cmd/harness ] || fail "want package ./cmd/harness, got '$pkg'"
[ "${CGO_ENABLED:-}" = 0 ] || fail "want CGO_ENABLED=0, got '${CGO_ENABLED:-}'"
echo "${GOOS:-}/${GOARCH:-}" >> "$FAKE/builds"
echo stub > "$out"
`

// installFakeGo writes fakeGo into a new bin directory and returns the directory and the FAKE
// directory it records in.
func installFakeGo(t *testing.T) (bin, fake string) {
	t.Helper()
	fake = t.TempDir()
	bin = filepath.Join(fake, "bin")
	write(t, filepath.Join(bin, "go"), fakeGo)
	if err := os.Chmod(filepath.Join(bin, "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, fake
}

// checkDist returns what is wrong with the output of package.sh for the targets ("os/arch"): the
// archives, the checksum file and install.sh, and nothing else.
func checkDist(t *testing.T, out, tag string, targets []string) (problems []string) {
	t.Helper()
	want := map[string]bool{"install.sh": true, "harness_" + tag + "_checksums.txt": true}
	for _, target := range targets {
		want["harness_"+tag+"_"+strings.Replace(target, "/", "_", 1)+".tar.gz"] = true
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, e := range entries {
		have[e.Name()] = true
		if !want[e.Name()] {
			problems = append(problems, "extra file "+e.Name())
		}
	}
	for name := range want {
		if !have[name] {
			problems = append(problems, "missing file "+name)
		}
	}
	sums, err := os.ReadFile(filepath.Join(out, "harness_"+tag+"_checksums.txt"))
	if err != nil {
		return append(problems, err.Error())
	}
	if lines := strings.Split(strings.TrimSpace(string(sums)), "\n"); len(lines) != len(targets)+1 {
		problems = append(problems, fmt.Sprintf("checksums has %d lines, want one per archive and one for install.sh:\n%s", len(lines), sums))
	}
	for name := range want {
		if name != "harness_"+tag+"_checksums.txt" && !strings.Contains(string(sums), "  "+name+"\n") {
			problems = append(problems, "the checksum file has no line for "+name)
		}
	}
	return problems
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// TestPackageWithAFakeGo runs package.sh with its default targets and a fake go on its PATH only: it
// checks the build calls (target, release flags) and the packaging, without compiling anything.
func TestPackageWithAFakeGo(t *testing.T) {
	t.Parallel()
	needTools(t, "tar")
	bin, fake := installFakeGo(t)
	out := filepath.Join(t.TempDir(), "dist")
	cmd := exec.Command("sh", filepath.Join(scriptsDir(t), "package.sh"), "v9.9.9", out)
	cmd.Dir = repoRoot(t)
	// A stray CGO_ENABLED or TARGETS in the caller's environment must not hide a regression or fail the test.
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "FAKE="+fake,
		"CGO_ENABLED=1", "TARGETS=")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("package.sh: %v\n%s", err, b)
	}
	builds, err := os.ReadFile(filepath.Join(fake, "builds"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Fields(string(builds)), defaultTargets; strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("builds = %v, want one for each of %v", got, want)
	}
	if problems := checkDist(t, out, "v9.9.9", defaultTargets); len(problems) > 0 {
		t.Errorf("dist: %s", strings.Join(problems, "; "))
	}
	installed, err := os.ReadFile(filepath.Join(out, "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if source, _ := os.ReadFile(filepath.Join(scriptsDir(t), "install.sh")); !bytes.Equal(installed, source) {
		t.Error("the install.sh of the release is not release/install.sh")
	}
}

// TestFakeGoRefusesABadCall checks that the fake go fails, naming the argument, when a build call
// lacks one, so that a package.sh that drops it cannot pass.
func TestFakeGoRefusesABadCall(t *testing.T) {
	t.Parallel()
	needTools(t)
	bin, fake := installFakeGo(t)
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"no -o", []string{"build", "-trimpath", "-ldflags=-s -w", "./cmd/harness"}, "-o"},
		{"no -trimpath", []string{"build", "-ldflags=-s -w", "-o", "x", "./cmd/harness"}, "-trimpath"},
		{"no -ldflags", []string{"build", "-trimpath", "-o", "x", "./cmd/harness"}, "-ldflags"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Through sh: executing a file just written can fail with "text file busy", when a process
			// another parallel test forks still holds it open for writing.
			cmd := exec.Command("sh", append([]string{filepath.Join(bin, "go")}, c.args...)...)
			cmd.Dir = t.TempDir()
			cmd.Env = append(os.Environ(), "FAKE="+fake, "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
			b, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(b), "missing argument "+c.want) {
				t.Errorf("err = %v, want the missing argument %s named:\n%s", err, c.want, b)
			}
		})
	}
	cmd := exec.Command("sh", filepath.Join(bin, "go"), "build", "-trimpath", "-ldflags=-s -w", "-o", "x", "./cmd/harness")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "FAKE="+fake, "CGO_ENABLED=1")
	if b, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(b), "CGO_ENABLED=0") {
		t.Errorf("err = %v, want CGO_ENABLED=0 named:\n%s", err, b)
	}
}

// TestCheckDistNamesAMissingArchive checks that checkDist fails, naming the archive, when package.sh
// leaves a target out (or adds one).
func TestCheckDistNamesAMissingArchive(t *testing.T) {
	t.Parallel()
	needTools(t, "tar")
	bin, fake := installFakeGo(t)
	out := filepath.Join(t.TempDir(), "dist")
	cmd := exec.Command("sh", filepath.Join(scriptsDir(t), "package.sh"), "v9.9.9", out)
	cmd.Dir = repoRoot(t)
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "FAKE="+fake,
		"TARGETS=linux/amd64 linux/arm64 darwin/amd64")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("package.sh: %v\n%s", err, b)
	}
	problems := strings.Join(checkDist(t, out, "v9.9.9", defaultTargets), "; ")
	if !strings.Contains(problems, "missing file harness_v9.9.9_darwin_arm64.tar.gz") {
		t.Errorf("problems = %q, want the missing archive named", problems)
	}
	problems = strings.Join(checkDist(t, out, "v9.9.9", defaultTargets[:2]), "; ")
	if !strings.Contains(problems, "extra file harness_v9.9.9_darwin_amd64.tar.gz") {
		t.Errorf("problems = %q, want the extra archive named", problems)
	}
}

// TestPackageBuildsTheFourTargets runs package.sh with its default targets and the real go: four
// archives and a checksum file that covers them and install.sh, the darwin/amd64 one holding a
// Mach-O x86_64 binary. Four builds, three cross-compiled: opt in with HARNESS_DIST_IT=1.
func TestPackageBuildsTheFourTargets(t *testing.T) {
	if os.Getenv("HARNESS_DIST_IT") != "1" {
		t.Skip("builds the four release targets for real; set HARNESS_DIST_IT=1 (make test-dist-it) to run it")
	}
	needTools(t, "go", "tar")
	out := filepath.Join(t.TempDir(), "dist")
	cmd := exec.Command("sh", filepath.Join(scriptsDir(t), "package.sh"), "v9.9.9", out)
	cmd.Dir = repoRoot(t)
	cmd.Env = append(os.Environ(), "TARGETS=")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("package.sh: %v\n%s", err, b)
	}
	if problems := checkDist(t, out, "v9.9.9", defaultTargets); len(problems) > 0 {
		t.Errorf("dist: %s", strings.Join(problems, "; "))
	}
	// A Mach-O header: the magic 0xfeedfacf (little endian), then the CPU type, 0x01000007 for x86_64.
	empty := t.TempDir()
	if b, err := exec.Command("tar", "-xzf", filepath.Join(out, "harness_v9.9.9_darwin_amd64.tar.gz"), "-C", empty).CombinedOutput(); err != nil {
		t.Fatalf("tar: %v\n%s", err, b)
	}
	bin, err := os.ReadFile(filepath.Join(empty, "harness_v9.9.9_darwin_amd64", "bin", "harness"))
	if err != nil {
		t.Fatal(err)
	}
	if len(bin) < 8 || fmt.Sprintf("% x", bin[:8]) != "cf fa ed fe 07 00 00 01" {
		t.Errorf("the darwin/amd64 binary does not start with a Mach-O x86_64 header: % x", bin[:8])
	}
}

func TestUpload(t *testing.T) {
	needTools(t)
	dist := t.TempDir()
	write(t, filepath.Join(dist, "a.tar.gz"), "a")
	write(t, filepath.Join(dist, "install.sh"), "i")
	write(t, filepath.Join(dist, "sums.txt"), "s")
	pkg := "pkg_ai-bot_generic_harness_v1.0.0_"

	t.Run("new package version", func(t *testing.T) {
		fake := fakeCurl(t)
		answer(t, fake, "PUT_"+pkg+"a.tar.gz", 201, `{}`)
		answer(t, fake, "PUT_"+pkg+"install.sh", 201, `{}`)
		answer(t, fake, "PUT_"+pkg+"sums.txt", 201, `{}`)
		out, err := run(t, t.TempDir(), fake, "upload.sh", "v1.0.0", dist)
		if err != nil || !strings.Contains(out, "http://forge/ai-bot/-/packages/generic/harness/v1.0.0") {
			t.Fatalf("err = %v:\n%s", err, out)
		}
		got := calls(t, fake)
		for _, want := range []string{"-X PUT", "-T " + filepath.Join(dist, "a.tar.gz"), "http://forge/api/packages/ai-bot/generic/harness/v1.0.0/sums.txt", "-T " + filepath.Join(dist, "install.sh"), "http://forge/api/packages/ai-bot/generic/harness/v1.0.0/install.sh"} {
			if !strings.Contains(got, want) {
				t.Errorf("calls miss %q:\n%s", want, got)
			}
		}
		if sent, _ := os.ReadFile(filepath.Join(fake, "sent_PUT_"+pkg+"a.tar.gz")); string(sent) != "a" {
			t.Errorf("sent %q, want the file", sent)
		}
		if strings.Contains(got, token) || strings.Contains(out, token) {
			t.Error("the token leaked")
		}
	})

	t.Run("rerun replaces the files instead of failing on 409", func(t *testing.T) {
		fake := fakeCurl(t)
		answer(t, fake, "DELETE_"+pkg+"a.tar.gz", 204, ``)
		answer(t, fake, "PUT_"+pkg+"a.tar.gz", 201, `{}`)
		answer(t, fake, "PUT_"+pkg+"install.sh", 201, `{}`)
		answer(t, fake, "PUT_"+pkg+"sums.txt", 201, `{}`) // sums.txt was not there: its DELETE answers 404
		out, err := run(t, t.TempDir(), fake, "upload.sh", "v1.0.0", dist)
		if err != nil {
			t.Fatalf("err = %v:\n%s", err, out)
		}
		if got := calls(t, fake); !strings.Contains(got, "-X DELETE") || strings.Count(got, "-X PUT") != 3 {
			t.Errorf("want a DELETE of the old file and three PUTs:\n%s", got)
		}
	})

	t.Run("the registry refuses", func(t *testing.T) {
		fake := fakeCurl(t)
		answer(t, fake, "PUT_"+pkg+"a.tar.gz", 401, `{"message":"no"}`)
		out, err := run(t, t.TempDir(), fake, "upload.sh", "v1.0.0", dist)
		if err == nil || !strings.Contains(out, "HTTP 401") || strings.Contains(out, token) {
			t.Errorf("err = %v, want the platform's status without the token:\n%s", err, out)
		}
	})

	t.Run("a removal fails", func(t *testing.T) {
		fake := fakeCurl(t)
		answer(t, fake, "DELETE_"+pkg+"a.tar.gz", 500, `{}`)
		out, err := run(t, t.TempDir(), fake, "upload.sh", "v1.0.0", dist)
		if err == nil || !strings.Contains(out, "HTTP 500") {
			t.Errorf("err = %v, want HTTP 500 in:\n%s", err, out)
		}
	})
}

const cutReleasesMD = `# Release notes

## Unreleased (next after v0.12.0)

- **A thing.** See [usage](usage.md). **Action:** none.

## v0.12.0

- old.
`

// cutPointer is the line cut.sh keeps under "## Unreleased" and never releases.
const cutPointer = "Pending release notes are in `docs/releases.d/`, one file per change: the release gathers them into its section below."

// cutPointerMD is a releases.md with only the pointer under "## Unreleased".
const cutPointerMD = "# Release notes\n\n## Unreleased\n\n" + cutPointer + "\n\n## v0.12.0\n\n- old.\n"

// addNotes commits the files of docs/releases.d/ (name -> content) on the current branch.
func addNotes(t *testing.T, dir string, notes map[string]string) {
	t.Helper()
	if len(notes) == 0 {
		return
	}
	for name, content := range notes {
		write(t, filepath.Join(dir, "docs", "releases.d", filepath.FromSlash(name)), content)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "notes")
}

func TestCut(t *testing.T) {
	needTools(t, "jq", "base64")
	const pulls = "GET_pulls_state_open_limit_50_page_1"
	const openPR = `[{"html_url":"http://forge/o/r/pulls/9","head":{"ref":"release/v0.13.0"}}]`
	branch := "GET_branches_release_v0.13.0"
	cases := []struct {
		name     string
		version  string
		ref      string // the branch the run started on, main when empty
		releases string // docs/releases.md, cutReleasesMD when empty
		notes    map[string]string
		tags     []string
		answers  map[string][2]int // key -> status; the body is `{}`
		bodies   map[string]string
		wantErr  string
		wantLog  string
		wantAPI  bool // whether the platform was called at all
		wantCall []string
		noCall   []string
	}{
		{name: "new release", version: "v0.13.0", wantAPI: true, wantLog: "opened the release pull request: http://forge/o/r/pulls/10",
			wantCall: []string{"/repos/o/r/contents", "/repos/o/r/pulls"}, noCall: []string{"-X DELETE"}},
		{name: "no leading v", version: "0.13.0", wantErr: `"0.13.0" is not of the form`},
		{name: "pre-release", version: "v0.13.0-rc.1", wantErr: `"v0.13.0-rc.1" is not of the form`},
		{name: "leading zeros", version: "v0.13.01", wantErr: `"v0.13.01" is not of the form`},
		{name: "equal to Version", version: "v0.12.0", wantErr: "v0.12.0 is not above Version v0.12.0"},
		{name: "below Version", version: "v0.11.9", wantErr: "v0.11.9 is not above Version v0.12.0"},
		{name: "numeric order, not text", version: "v0.9.0", wantErr: "not above Version"},
		{name: "tag exists", version: "v0.13.0", tags: []string{"v0.13.0"}, wantErr: "the tag v0.13.0 exists"},
		{name: "not the default branch", version: "v0.13.0", ref: "feature/x", wantErr: `started on "feature/x"`},
		{name: "no Unreleased heading", version: "v0.13.0", releases: "# Release notes\n\n## v0.12.0\n\n- old.\n", wantErr: `no "## Unreleased" heading`},
		{name: "no Unreleased heading and a note", version: "v0.13.0", releases: "# Release notes\n\n## v0.12.0\n\n- old.\n",
			notes: map[string]string{"530.md": "- a.\n"}, wantErr: `no "## Unreleased" heading`},
		{name: "no entry under it and no note folder", version: "v0.13.0", releases: "# Release notes\n\n## Unreleased (next after v0.12.0)\n\n## v0.12.0\n\n- old.\n",
			wantErr: "no release note in docs/releases.d/ and no entry"},
		{name: "only the pointer and no note folder", version: "v0.13.0", releases: cutPointerMD, wantErr: "no release note in docs/releases.d/ and no entry"},
		{name: "a file that is not a note", version: "v0.13.0", releases: cutPointerMD,
			notes: map[string]string{"530.md": "- a.\n", "notes.md": "- b.\n"}, wantErr: `docs/releases.d/ holds "notes.md"`},
		{name: "a README", version: "v0.13.0", notes: map[string]string{"README.md": "about\n"}, wantErr: `holds "README.md"`},
		{name: "an upper-case suffix", version: "v0.13.0", notes: map[string]string{"530-B.md": "- a.\n"}, wantErr: `holds "530-B.md"`},
		{name: "a leading zero", version: "v0.13.0", notes: map[string]string{"0530.md": "- a.\n"}, wantErr: `holds "0530.md"`},
		{name: "a subdirectory", version: "v0.13.0", notes: map[string]string{"530.md": "- a.\n", "old/1.md": "- b.\n"}, wantErr: `holds "old"`},
		{name: "a blank note", version: "v0.13.0", releases: cutPointerMD,
			notes: map[string]string{"530.md": "- a.\n", "540.md": "\n  \n\t\n"}, wantErr: "the release note docs/releases.d/540.md holds no entry"},
		{name: "an empty note", version: "v0.13.0", notes: map[string]string{"540.md": ""}, wantErr: "docs/releases.d/540.md holds no entry"},
		{name: "a note with a TODO", version: "v0.13.0", releases: cutPointerMD,
			notes: map[string]string{"530.md": "- a.\n", "540.md": "- b. **Eval:** TODO(#540): the totals.\n"}, wantErr: "the release note docs/releases.d/540.md still holds a TODO"},
		{name: "a carried entry with a TODO", version: "v0.13.0", releases: "# Release notes\n\n## Unreleased\n\n- a. TODO: finish.\n\n## v0.12.0\n\n- old.\n",
			wantErr: `an entry under the "## Unreleased" heading of docs/releases.md still holds a TODO`},
		{name: "a note about TODOs, and a TODO in an older release", version: "v0.13.0", wantAPI: true,
			releases: "# Release notes\n\n## Unreleased\n\n## v0.12.0\n\n- old. TODO(#1): never done.\n",
			notes:    map[string]string{"530.md": "- The cut refuses a TODO marker. **Action:** none.\n"}, wantLog: "opened the release pull request"},
		{name: "an open pull request exists", version: "v0.13.0", wantAPI: true, wantLog: "already open: http://forge/o/r/pulls/9",
			answers: map[string][2]int{pulls: {200}}, bodies: map[string]string{pulls: openPR}, noCall: []string{"contents", "-X DELETE"}},
		{name: "an open pull request exists and two notes", version: "v0.13.0", releases: cutPointerMD, wantAPI: true,
			notes:   map[string]string{"512.md": "- b. **Action:** none.\n", "530.md": "- a. **Action:** none.\n"},
			wantLog: "already open: http://forge/o/r/pulls/9",
			answers: map[string][2]int{pulls: {200}}, bodies: map[string]string{pulls: openPR}, noCall: []string{"contents", "-X DELETE", "-X POST"}},
		{name: "a fork's pull request of the branch is not the release's", version: "v0.13.0", wantAPI: true,
			wantLog: "opened the release pull request: http://forge/o/r/pulls/10",
			answers: map[string][2]int{pulls: {200}, "GET_pulls_state_open_limit_50_page_2": {200}},
			bodies: map[string]string{pulls: `[{"html_url":"http://forge/x/r/pulls/9","head":{"ref":"release/v0.13.0","repo":{"full_name":"x/r"}}}]`,
				"GET_pulls_state_open_limit_50_page_2": `[]`},
			wantCall: []string{"/repos/o/r/contents"}},
		{name: "a left-over branch is made again", version: "v0.13.0", wantAPI: true, wantLog: "deleted the old branch release/v0.13.0",
			answers:  map[string][2]int{branch: {200}, "DELETE_branches_release_v0.13.0": {204}},
			wantCall: []string{"-X DELETE", "/repos/o/r/contents"}},
		{name: "the left-over branch cannot be deleted", version: "v0.13.0", wantAPI: true, wantErr: "delete the old branch release/v0.13.0: HTTP 403",
			answers: map[string][2]int{branch: {200}, "DELETE_branches_release_v0.13.0": {403}}, noCall: []string{"contents"}},
		{name: "the token cannot commit", version: "v0.13.0", wantAPI: true, wantErr: "HTTP 403",
			answers: map[string][2]int{"POST_contents": {403}}, noCall: []string{"/pulls "}},
		{name: "the token cannot open the pull request", version: "v0.13.0", wantAPI: true, wantErr: "open the pull request of v0.13.0: HTTP 401",
			answers: map[string][2]int{"POST_pulls": {401}}},
		{name: "the platform is unreachable", version: "v0.13.0", wantAPI: true, wantErr: "list the open pull requests: HTTP 000",
			answers: map[string][2]int{pulls: {0}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			releases := c.releases
			if releases == "" {
				releases = cutReleasesMD
			}
			dir := newRepo(t, "v0.12.0", releases)
			addNotes(t, dir, c.notes)
			for _, tag := range c.tags {
				gitIn(t, dir, "tag", tag)
			}
			fake := fakeCurl(t)
			answer(t, fake, pulls, 200, `[]`)
			answer(t, fake, "POST_contents", 201, `{}`)
			answer(t, fake, "POST_pulls", 201, `{"html_url":"http://forge/o/r/pulls/10"}`)
			for key, a := range c.answers {
				body := c.bodies[key]
				if body == "" {
					body = `{"message":"platform says no"}`
				}
				if a[0] == 0 { // no answer from the platform at all
					write(t, filepath.Join(fake, key+".status"), "000")
					continue
				}
				answer(t, fake, key, a[0], body)
			}
			ref := c.ref
			if ref == "" {
				ref = "main"
			}
			out, err := runEnv(t, dir, fake, []string{"REF_NAME=" + ref, "DEFAULT_BRANCH=main"}, "cut.sh", c.version)
			if (err != nil) != (c.wantErr != "") || !strings.Contains(out, c.wantErr) || !strings.Contains(out, c.wantLog) {
				t.Fatalf("err = %v, want %q and %q in:\n%s", err, c.wantErr, c.wantLog, out)
			}
			got := calls(t, fake)
			if (got != "") != c.wantAPI {
				t.Errorf("calls = %q, want the platform called: %v", got, c.wantAPI)
			}
			for _, want := range c.wantCall {
				if !strings.Contains(got, want) {
					t.Errorf("calls miss %q:\n%s", want, got)
				}
			}
			for _, bad := range c.noCall {
				if strings.Contains(got, bad) {
					t.Errorf("unexpected %q in calls:\n%s", bad, got)
				}
			}
			if strings.Contains(out, token) || strings.Contains(got, token) {
				t.Errorf("the token leaked:\n%s\n%s", out, got)
			}
		})
	}
}

// TestCutGathersTheReleaseNotes checks what the cut sends: one commit on a new branch from the
// default branch that sets Version, adds the release's section below "## Unreleased" (the notes by
// descending issue and then name, then the entries left under the heading), leaves the pointer
// alone under it, deletes the gathered notes at their blobs and names no other file; and a pull
// request titled for the release whose description is the section. notes.sh reads the section.
func TestCutGathersTheReleaseNotes(t *testing.T) {
	needTools(t, "jq", "base64")
	const tail = "\n\n## v0.12.0\n\n- old.\n"
	cases := []struct {
		name     string
		releases string
		notes    map[string]string
		wantBody string   // the body of the "## v0.13.0" section
		wantHead string   // the "## Unreleased" heading kept, "## Unreleased" when empty
		wantDel  []string // the notes deleted, in order
		wantLog  string
	}{
		{name: "two notes", releases: cutPointerMD,
			notes:    map[string]string{"512.md": "- **Older (#512).** See [usage](usage.md). **Action:** none.\n", "530.md": "- **Newer (#530).** **Action:** none.\n"},
			wantBody: "- **Newer (#530).** **Action:** none.\n- **Older (#512).** See [usage](usage.md). **Action:** none.",
			wantDel:  []string{"530.md", "512.md"},
			wantLog:  `gathered the release notes docs/releases.d/530.md docs/releases.d/512.md; carried 0 entries from under "## Unreleased"`},
		{name: "a note and an entry added the old way",
			releases: "# Release notes\n\n## Unreleased\n\n" + cutPointer + "\n- **Old way.**\n  More of it. **Action:** none." + tail,
			notes:    map[string]string{"540.md": "- **Note (#540).** **Action:** none.\n"},
			wantBody: "- **Note (#540).** **Action:** none.\n- **Old way.**\n  More of it. **Action:** none.",
			wantDel:  []string{"540.md"},
			wantLog:  `gathered the release notes docs/releases.d/540.md; carried 1 entries`},
		{name: "two notes of one issue, the plain one first", releases: cutPointerMD,
			notes: map[string]string{"530-b.md": "- **B.** **Action:** none.\n", "530.md": "- **A.** **Action:** none.\n",
				"9.md": "- **Nine.** **Action:** none.\n", "1000-a2.md": "- **Thousand.** **Action:** none.\n"},
			wantBody: "- **Thousand.** **Action:** none.\n- **A.** **Action:** none.\n- **B.** **Action:** none.\n- **Nine.** **Action:** none.",
			wantDel:  []string{"1000-a2.md", "530.md", "530-b.md", "9.md"}},
		{name: "a note of several lines, blank lines around", releases: cutPointerMD,
			notes:    map[string]string{"530.md": "\n\n- **A.** First.\n\n  **Action:** required. Do both:\n  - nested.\n\n \n"},
			wantBody: "- **A.** First.\n\n  **Action:** required. Do both:\n  - nested.",
			wantDel:  []string{"530.md"}},
		{name: "no note, entries under an old heading", releases: cutReleasesMD,
			wantBody: "- **A thing.** See [usage](usage.md). **Action:** none.",
			wantHead: "## Unreleased (next after v0.12.0)",
			wantLog:  `gathered no release note; carried 1 entries from under "## Unreleased"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := newRepo(t, "v0.12.0", c.releases)
			addNotes(t, dir, c.notes)
			fake := fakeCurl(t)
			answer(t, fake, "GET_pulls_state_open_limit_50_page_1", 200, `[{"head":{"ref":"release/v0.14.0"},"html_url":"x"}]`)
			answer(t, fake, "GET_pulls_state_open_limit_50_page_2", 200, `[]`)
			answer(t, fake, "POST_contents", 201, `{}`)
			answer(t, fake, "POST_pulls", 201, `{"html_url":"http://forge/o/r/pulls/10"}`)
			out, err := runEnv(t, dir, fake, []string{"REF_NAME=main", "DEFAULT_BRANCH=main"}, "cut.sh", "v0.13.0")
			if err != nil || !strings.Contains(out, c.wantLog) {
				t.Fatalf("cut.sh: %v, want %q in:\n%s", err, c.wantLog, out)
			}

			var commit struct {
				Branch    string `json:"branch"`
				NewBranch string `json:"new_branch"`
				Message   string
				Files     []struct{ Operation, Path, Sha, Content string }
			}
			readJSON(t, filepath.Join(fake, "sent_POST_contents"), &commit)
			if commit.Branch != "main" || commit.NewBranch != "release/v0.13.0" || commit.Message != "chore(release): v0.13.0" || len(commit.Files) != 2+len(c.wantDel) {
				t.Fatalf("commit = %+v", commit)
			}
			head := c.wantHead
			if head == "" {
				head = "## Unreleased"
			}
			wantReleases := "# Release notes\n\n" + head + "\n\n" + cutPointer + "\n\n## v0.13.0\n\n" + c.wantBody + tail
			wantVersion := "package version\n\n// comment\nconst Version = \"v0.13.0\"\n"
			var releases string
			for i, f := range commit.Files {
				if blob := gitIn(t, dir, "rev-parse", "HEAD:"+f.Path); f.Sha != blob {
					t.Errorf("%s sha = %s, want the blob %s of the tip", f.Path, f.Sha, blob)
				}
				if i >= 2 {
					if want := "docs/releases.d/" + c.wantDel[i-2]; f.Operation != "delete" || f.Path != want || f.Content != "" {
						t.Errorf("file %d = %s %s, want a delete of %s", i, f.Operation, f.Path, want)
					}
					continue
				}
				wantPath, want := []string{"internal/version/version.go", "docs/releases.md"}[i], []string{wantVersion, wantReleases}[i]
				got, err := base64.StdEncoding.DecodeString(f.Content)
				if f.Operation != "update" || f.Path != wantPath || err != nil || string(got) != want {
					t.Errorf("file %d = %s %s %q (err %v), want an update of %s to %q", i, f.Operation, f.Path, got, err, wantPath, want)
				}
				releases = string(got)
			}

			var pr struct{ Title, Head, Base, Body string }
			readJSON(t, filepath.Join(fake, "sent_POST_pulls"), &pr)
			if pr.Title != "chore(release): v0.13.0" || pr.Head != "release/v0.13.0" || pr.Base != "main" || strings.TrimSpace(pr.Body) != c.wantBody {
				t.Errorf("pull request = %+v, want the body %q", pr, c.wantBody)
			}

			// The release job reads the committed section.
			rel := newRepo(t, "v0.13.0", releases)
			gitIn(t, rel, "tag", "v0.12.0")
			merge(t, rel, "Merge pull request 'chore(release): v0.13.0' (#600) from release/v0.13.0 into main")
			gitIn(t, rel, "tag", "v0.13.0")
			notes, err := run(t, rel, fake, "notes.sh", "v0.13.0")
			if err != nil {
				t.Fatalf("notes.sh: %v\n%s", err, notes)
			}
			for _, line := range strings.Split(c.wantBody, "\n") {
				line, _, _ = strings.Cut(strings.TrimSpace(line), " See [usage](usage.md).") // notes.sh rewrites the link
				if line != "" && !strings.Contains(notes, line) {
					t.Errorf("the release notes miss %q:\n%s", line, notes)
				}
			}
			if strings.Contains(notes, "releases.d") {
				t.Errorf("the release notes hold the pointer:\n%s", notes)
			}
		})
	}
}

// TestCutTakesALargeReleasesFile checks that cut.sh hands docs/releases.md to jq in a file: Linux
// refuses a single argument over 128 KiB, and macOS arguments over 1 MiB in all, so the history here
// passes both.
func TestCutTakesALargeReleasesFile(t *testing.T) {
	needTools(t, "jq", "base64")
	history := strings.Repeat("- **An old entry.** "+strings.Repeat("x", 1000)+"\n", 1100)
	dir := newRepo(t, "v0.12.0", cutPointerMD+history)
	addNotes(t, dir, map[string]string{"530.md": "- **Newer (#530).** **Action:** none.\n"})
	fake := fakeCurl(t)
	answer(t, fake, "GET_pulls_state_open_limit_50_page_1", 200, `[]`)
	answer(t, fake, "POST_contents", 201, `{}`)
	answer(t, fake, "POST_pulls", 201, `{"html_url":"http://forge/o/r/pulls/10"}`)
	if out, err := runEnv(t, dir, fake, []string{"REF_NAME=main", "DEFAULT_BRANCH=main"}, "cut.sh", "v0.13.0"); err != nil {
		t.Fatalf("cut.sh: %v\n%s", err, out)
	}
	var commit struct {
		Files []struct{ Path, Content string }
	}
	readJSON(t, filepath.Join(fake, "sent_POST_contents"), &commit)
	if len(commit.Files) != 3 || commit.Files[1].Path != "docs/releases.md" {
		t.Fatalf("%d files sent, want the version, docs/releases.md and the deleted note", len(commit.Files))
	}
	got, err := base64.StdEncoding.DecodeString(commit.Files[1].Content)
	if err != nil || !strings.HasSuffix(string(got), history) || !strings.Contains(string(got), "## v0.13.0\n\n- **Newer (#530).** **Action:** none.\n") {
		t.Errorf("docs/releases.md as sent (%d bytes, err %v) misses the new section or the history", len(got), err)
	}
}

// Release notes for the scheduled cut: one that asks for action and one that does not, the latter
// first in the section (higher issue).
var (
	noteAction   = "- **Feature (#555).** **Action:** required. Run `harness upgrade`.\n"
	noteNoChange = "- **Tweak (#560).** **Action:** none.\n"
)

// scheduledPR is a list of open pull requests holding one from a release branch of head repo.
func scheduledPR(ref, repo string) string {
	return `[{"html_url":"http://forge/o/r/pulls/9","head":{"ref":"` + ref + `","repo":{"full_name":"` + repo + `"}}}]`
}

// TestCutScheduled runs cut.sh with no argument, the scheduled run: it picks the version from
// Version and the entries, skips a quiet week or an open release pull request with success, and
// otherwise opens the release pull request with a summary line and the entries that ask for
// action first.
func TestCutScheduled(t *testing.T) {
	needTools(t, "jq", "base64")
	const pulls = "GET_pulls_state_open_limit_50_page_1"
	cases := []struct {
		name      string
		version   string // Version, v0.14.1 when empty
		releases  string // cutPointerMD when empty
		notes     map[string]string
		tags      []string
		env       []string // more environment, DEFAULT_BRANCH=main first
		answers   map[string]string
		statuses  map[string]int
		wantErr   string
		wantLog   []string
		wantTitle string   // the pull request opened, none when empty
		wantBody  string   // the pull request's description, checked when not empty
		wantCall  []string // substrings of the calls
		noCall    []string
	}{
		{name: "a minor release (AC-1, AC-3, AC-4, AC-8)",
			notes:     map[string]string{"555.md": noteAction, "560.md": noteNoChange},
			wantLog:   []string{`release: scheduled: cutting v0.15.0, a minor release after v0.14.1: the action level of 1 of 2 entries is optional or required`, "opened the release pull request"},
			wantTitle: "chore(release): v0.15.0",
			wantBody:  "Release v0.15.0, a minor release, the version picked by the cut: 1 of 2 entries ask for action in onboarded repositories.\n\n" + noteAction + noteNoChange,
			noCall:    []string{"/tags", "/releases", "-X DELETE"}},
		{name: "a patch release when the level of every entry is none (AC-2)",
			notes:     map[string]string{"555.md": "- **A.** **Action:** None.\n", "560.md": "- **B.** **Action:** none.\n"},
			wantLog:   []string{`v0.14.2, a patch release after v0.14.1: the action level of all 2 entries is none`},
			wantTitle: "chore(release): v0.14.2",
			wantBody:  "Release v0.14.2, a patch release, the version picked by the cut: 0 of 2 entries ask for action in onboarded repositories.\n\n- **B.** **Action:** none.\n- **A.** **Action:** None.\n"},
		{name: "optional and required ask for action, in the order of the section (AC-19)",
			notes: map[string]string{
				"570.md": "- **One.** No change needed. **Action:** none.\n",
				"565.md": "- **Two.** **Action:** optional. Set `x` to keep the old way.\n",
				"560.md": "- **Three.** **Action:** required. Run `harness upgrade`.\n"},
			wantTitle: "chore(release): v0.15.0",
			wantBody: "Release v0.15.0, a minor release, the version picked by the cut: 2 of 3 entries ask for action in onboarded repositories.\n\n" +
				"- **Two.** **Action:** optional. Set `x` to keep the old way.\n- **Three.** **Action:** required. Run `harness upgrade`.\n- **One.** No change needed. **Action:** none.\n"},
		{name: "one optional note makes a minor release",
			notes:     map[string]string{"555.md": "- **A.** No change needed. **Action:** optional. Read it.\n"},
			wantTitle: "chore(release): v0.15.0"},
		{name: "carried entries",
			releases:  "# Release notes\n\n## Unreleased\n\n" + cutPointer + "\n\n- **Old.** **Action:**\n  None.\n- **Older.** **Action:** Optional.\n  Later, maybe.\n* **Oldest.** **Action:** required. Now.\n\n## v0.14.1\n\n- old.\n",
			notes:     map[string]string{"560.md": "- **Note.** **Action:** NONE.\n"},
			wantLog:   []string{"carried 3 entries"},
			wantTitle: "chore(release): v0.15.0",
			wantBody: "Release v0.15.0, a minor release, the version picked by the cut: 2 of 4 entries ask for action in onboarded repositories.\n\n" +
				"- **Older.** **Action:** Optional.\n  Later, maybe.\n* **Oldest.** **Action:** required. Now.\n- **Note.** **Action:** NONE.\n- **Old.** **Action:**\n  None.\n"},
		{name: "a note with no level", notes: map[string]string{"555.md": noteAction, "560.md": "- **Tweak.** No change needed.\n"},
			wantErr: "the release note docs/releases.d/560.md has no readable action level", noCall: []string{"-X POST", "-X DELETE", "/pulls"}},
		{name: "nothing waits (AC-5)",
			wantLog: []string{"release: scheduled: nothing waits for a release"},
			noCall:  []string{"-X POST", "-X DELETE", "/pulls"}},
		{name: "a release pull request is open (AC-6)",
			notes:   map[string]string{"555.md": noteAction},
			answers: map[string]string{pulls: scheduledPR("release/v0.15.0", "o/r")},
			wantLog: []string{"release: scheduled: a release pull request is open, http://forge/o/r/pulls/9"},
			noCall:  []string{"-X POST", "-X DELETE", "/branches"}},
		{name: "the release pull request of another version is open",
			notes:   map[string]string{"555.md": noteAction},
			answers: map[string]string{pulls: scheduledPR("release/v0.14.2", "o/r")},
			wantLog: []string{"a release pull request is open, http://forge/o/r/pulls/9"},
			noCall:  []string{"-X POST"}},
		{name: "a fork's release branch is no release pull request",
			notes:     map[string]string{"555.md": noteAction},
			answers:   map[string]string{pulls: scheduledPR("release/v0.15.0", "someone/r")},
			wantTitle: "chore(release): v0.15.0"},
		{name: "a branch that is not a release is no release pull request",
			notes:     map[string]string{"555.md": noteAction},
			answers:   map[string]string{pulls: scheduledPR("release/v0.15", "o/r")},
			wantTitle: "chore(release): v0.15.0"},
		{name: "the tag exists (AC-9)", notes: map[string]string{"555.md": noteAction}, tags: []string{"v0.15.0"},
			wantErr: "the tag v0.15.0 exists", noCall: []string{"-X POST", "-X DELETE"}},
		{name: "a file that is not a note (AC-10)", notes: map[string]string{"555.md": noteAction, "README.md": "about\n"},
			wantErr: `holds "README.md"`, noCall: []string{"-X POST", "-X DELETE", "/pulls"}},
		{name: "a note with a TODO", notes: map[string]string{"555.md": "- **A.** TODO(#555): measure.\n"},
			wantErr: "docs/releases.d/555.md still holds a TODO", noCall: []string{"-X POST", "-X DELETE", "/pulls"}},
		{name: "an empty note", notes: map[string]string{"555.md": ""},
			wantErr: "docs/releases.d/555.md holds no entry", noCall: []string{"-X POST"}},
		{name: "Version is not semver", version: "v0.14", notes: map[string]string{"555.md": noteAction},
			wantErr: `Version "v0.14" in internal/version/version.go is not of the form`, noCall: []string{"-X POST"}},
		{name: "no Unreleased heading", releases: "# Release notes\n\n## v0.14.1\n\n- old.\n", notes: map[string]string{"555.md": noteAction},
			wantErr: `no "## Unreleased" heading`, noCall: []string{"-X POST"}},
		{name: "a left-over branch is made again (AC-11)", notes: map[string]string{"555.md": noteAction},
			statuses:  map[string]int{"GET_branches_release_v0.15.0": 200, "DELETE_branches_release_v0.15.0": 204},
			wantLog:   []string{"deleted the old branch release/v0.15.0"},
			wantTitle: "chore(release): v0.15.0",
			wantCall:  []string{"-X DELETE", "%{http_code} http://forge/api/v1/repos/o/r/branches/release/v0.15.0\n"}},
		{name: "the pull requests cannot be listed (AC-12)", notes: map[string]string{"555.md": noteAction},
			statuses: map[string]int{pulls: 500},
			wantErr:  "list the open pull requests: HTTP 500", noCall: []string{"-X POST", "-X DELETE"}},
		{name: "the default branch is read from the API", notes: map[string]string{"555.md": noteAction},
			env:       []string{"DEFAULT_BRANCH="},
			answers:   map[string]string{"GET": `{"default_branch":"main"}`},
			wantTitle: "chore(release): v0.15.0",
			wantCall:  []string{"%{http_code} http://forge/api/v1/repos/o/r\n"}},
		{name: "the default branch cannot be read", notes: map[string]string{"555.md": noteAction},
			env: []string{"DEFAULT_BRANCH="}, statuses: map[string]int{"GET": 500},
			wantErr: "read the default branch of o/r: HTTP 500", noCall: []string{"-X POST", "/pulls"}},
		{name: "started on another branch than the one the API names", notes: map[string]string{"555.md": noteAction},
			env:     []string{"DEFAULT_BRANCH=", "REF_NAME=feature/x"},
			answers: map[string]string{"GET": `{"default_branch":"main"}`},
			wantErr: `started on "feature/x"`, noCall: []string{"-X POST"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			version, releases := c.version, c.releases
			if version == "" {
				version = "v0.14.1"
			}
			if releases == "" {
				releases = cutPointerMD
			}
			dir := newRepo(t, version, releases)
			addNotes(t, dir, c.notes)
			for _, tag := range c.tags {
				gitIn(t, dir, "tag", tag)
			}
			fake := fakeCurl(t)
			answer(t, fake, pulls, 200, `[]`)
			answer(t, fake, "GET_pulls_state_open_limit_50_page_2", 200, `[]`)
			answer(t, fake, "POST_contents", 201, `{}`)
			answer(t, fake, "POST_pulls", 201, `{"html_url":"http://forge/o/r/pulls/10"}`)
			for key, body := range c.answers {
				answer(t, fake, key, 200, body)
			}
			for key, status := range c.statuses {
				answer(t, fake, key, status, `{"message":"platform says no"}`)
			}
			out, err := runEnv(t, dir, fake, append([]string{"REF_NAME=main", "DEFAULT_BRANCH=main"}, c.env...), "cut.sh")
			if (err != nil) != (c.wantErr != "") || !strings.Contains(out, c.wantErr) {
				t.Fatalf("err = %v, want %q in:\n%s", err, c.wantErr, out)
			}
			for _, want := range c.wantLog {
				if !strings.Contains(out, want) {
					t.Errorf("the log misses %q:\n%s", want, out)
				}
			}
			if c.wantErr == "" {
				if n := strings.Count(out, "release: scheduled:"); n != 1 {
					t.Errorf("%d outcome lines, want one:\n%s", n, out)
				}
			}
			got := calls(t, fake)
			for _, want := range c.wantCall {
				if !strings.Contains(got, want) {
					t.Errorf("calls miss %q:\n%s", want, got)
				}
			}
			for _, bad := range c.noCall {
				if strings.Contains(got, bad) {
					t.Errorf("unexpected %q in calls:\n%s", bad, got)
				}
			}
			if strings.Contains(out, token) || strings.Contains(got, token) {
				t.Errorf("the token leaked:\n%s\n%s", out, got)
			}
			_, statErr := os.Stat(filepath.Join(fake, "sent_POST_pulls"))
			if c.wantTitle == "" {
				if statErr == nil {
					t.Fatalf("a pull request was opened:\n%s", got)
				}
				return
			}
			var pr struct{ Title, Head, Base, Body string }
			readJSON(t, filepath.Join(fake, "sent_POST_pulls"), &pr)
			v := strings.TrimPrefix(c.wantTitle, "chore(release): ")
			if pr.Title != c.wantTitle || pr.Head != "release/"+v || pr.Base != "main" {
				t.Errorf("pull request = %+v, want %q from release/%s into main", pr, c.wantTitle, v)
			}
			if c.wantBody != "" && pr.Body != c.wantBody {
				t.Errorf("body =\n%s\nwant\n%s", pr.Body, c.wantBody)
			}
		})
	}
}

// TestCutScheduledMakesTheManualCommit checks that a scheduled run and a manual run of the version
// it picks send the same commit, branch and title (AC-1, AC-7), and that only the scheduled one
// starts its description with the summary line; and that an empty version still fails a manual run.
func TestCutScheduledMakesTheManualCommit(t *testing.T) {
	needTools(t, "jq", "base64")
	notes := map[string]string{"555.md": noteAction, "560.md": noteNoChange}
	sent := func(args ...string) (commit []byte, pr struct{ Title, Head, Base, Body string }) {
		dir := newRepo(t, "v0.14.1", cutPointerMD)
		addNotes(t, dir, notes)
		fake := fakeCurl(t)
		answer(t, fake, "GET_pulls_state_open_limit_50_page_1", 200, `[]`)
		answer(t, fake, "POST_contents", 201, `{}`)
		answer(t, fake, "POST_pulls", 201, `{"html_url":"http://forge/o/r/pulls/10"}`)
		if out, err := runEnv(t, dir, fake, []string{"REF_NAME=main", "DEFAULT_BRANCH=main"}, "cut.sh", args...); err != nil {
			t.Fatalf("cut.sh %v: %v\n%s", args, err, out)
		}
		commit, err := os.ReadFile(filepath.Join(fake, "sent_POST_contents"))
		if err != nil {
			t.Fatal(err)
		}
		readJSON(t, filepath.Join(fake, "sent_POST_pulls"), &pr)
		return commit, pr
	}
	scheduledCommit, scheduled := sent()
	manualCommit, manual := sent("v0.15.0")
	if !bytes.Equal(scheduledCommit, manualCommit) {
		t.Errorf("the commits differ:\nscheduled %s\nmanual    %s", scheduledCommit, manualCommit)
	}
	if scheduled.Title != manual.Title || scheduled.Head != manual.Head || scheduled.Base != manual.Base || manual.Title != "chore(release): v0.15.0" {
		t.Errorf("scheduled %+v, manual %+v", scheduled, manual)
	}
	if want := noteAction + noteNoChange; manual.Body != want {
		t.Errorf("manual body = %q, want %q: no summary line, the entry that asks for action first", manual.Body, want)
	}
	if !strings.HasSuffix(scheduled.Body, "\n\n"+manual.Body) || !strings.HasPrefix(scheduled.Body, "Release v0.15.0, a minor release, the version picked by the cut: ") {
		t.Errorf("scheduled body = %q, want the summary line and then %q", scheduled.Body, manual.Body)
	}

	dir := newRepo(t, "v0.14.1", cutPointerMD)
	addNotes(t, dir, notes)
	fake := fakeCurl(t)
	out, err := runEnv(t, dir, fake, []string{"REF_NAME=main", "DEFAULT_BRANCH=main"}, "cut.sh", "")
	if err == nil || !strings.Contains(out, `"" is not of the form vMAJOR.MINOR.PATCH`) || calls(t, fake) != "" {
		t.Errorf("an empty version: err = %v, want it refused before any call:\n%s", err, out)
	}
}

// TestNotesOfTwoBranchesMergeWithoutConflict checks the point of the notes: two branches of the same
// commit that each add one merge one after the other without a conflict.
func TestNotesOfTwoBranchesMergeWithoutConflict(t *testing.T) {
	needTools(t)
	dir := newRepo(t, "v0.12.0", cutPointerMD)
	for _, n := range []string{"530", "531"} {
		gitIn(t, dir, "checkout", "-q", "-b", "ai/"+n, "main")
		addNotes(t, dir, map[string]string{n + ".md": "- **Change " + n + ".**\n"})
	}
	gitIn(t, dir, "checkout", "-q", "main")
	gitIn(t, dir, "merge", "-q", "--no-ff", "-m", "first", "ai/530")
	gitIn(t, dir, "merge", "-q", "--no-ff", "-m", "second", "ai/531") // fails the test on a conflict
	if got := gitIn(t, dir, "ls-tree", "--name-only", "HEAD", "docs/releases.d/"); got != "docs/releases.d/530.md\ndocs/releases.d/531.md" {
		t.Errorf("notes on main = %q", got)
	}
}

// TestTheReleasesFileHoldsThePointer checks that docs/releases.md has, under "## Unreleased", the
// pointer as cut.sh writes it, so the cut never releases it as an entry.
func TestTheReleasesFileHoldsThePointer(t *testing.T) {
	script, err := os.ReadFile(filepath.Join(scriptsDir(t), "cut.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(script), "\npointer='"+cutPointer+"'\n") {
		t.Errorf("cut.sh does not define the pointer %q", cutPointer)
	}
	releases, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "releases.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(releases), "\n## Unreleased\n\n"+cutPointer+"\n") {
		t.Errorf("docs/releases.md has no line %q right under its \"## Unreleased\" heading", cutPointer)
	}
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v\n%s", path, err, b)
	}
}
