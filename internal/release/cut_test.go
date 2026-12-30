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

// ciPassed is a commit status with every CI job passed; a job of another workflow does not count.
const ciPassed = `{"statuses":[{"context":"ci / test (push)","status":"success"},{"context":"ci / race (push)","status":"success"},{"context":"image / build (push)","status":"pending"}]}`

// cutPlatform is a fake platform that accepts the release of dir's HEAD: it is the tip of main, its
// CI passed and the commit is taken. statusKey is the key of its CI status.
func cutPlatform(t *testing.T, dir string) (fake, statusKey string) {
	t.Helper()
	fake = fakeCurl(t)
	head := gitIn(t, dir, "rev-parse", "HEAD")
	statusKey = "GET_commits_" + head + "_status_limit_100"
	answer(t, fake, "GET_branches_main", 200, `{"commit":{"id":"`+head+`"}}`)
	answer(t, fake, statusKey, 200, ciPassed)
	answer(t, fake, "POST_contents", 201, `{}`)
	return fake, statusKey
}

func TestCut(t *testing.T) {
	needTools(t, "jq", "base64")
	const note = "- a. **Action:** none.\n"
	const status = "status" // stands for the key of the commit's CI status in answers
	type reply struct {
		status int // 0 when the platform does not answer
		body   string
	}
	no := `{"message":"platform says no"}`
	cases := []struct {
		name     string
		bump     string // minor when empty
		current  string // Version, v0.12.3 when empty
		env      []string
		releases string // docs/releases.md, cutPointerMD when empty
		notes    map[string]string
		tags     []string
		answers  map[string]reply
		want     string // the version committed, none when empty
		wantErr  string
		wantLog  string
		local    bool // refused before any call to the platform
	}{
		{name: "patch", bump: "patch", notes: map[string]string{"530.md": note}, want: "v0.12.4", wantLog: "v0.12.4 is a patch release: 0 of 1 entries ask for action"},
		{name: "minor", bump: "minor", notes: map[string]string{"530.md": note}, want: "v0.13.0"},
		{name: "major", bump: "major", notes: map[string]string{"530.md": note}, want: "v1.0.0"},
		{name: "numbers, not text", bump: "minor", current: "v1.9.9", notes: map[string]string{"530.md": note}, want: "v1.10.0"},
		{name: "the entries that ask for action are counted", want: "v0.13.0", wantLog: "2 of 3 entries ask for action",
			releases: "# Release notes\n\n## Unreleased\n\n- a. **Action:** optional. Look.\n- b. **Action:** none.\n\n## v0.12.3\n\n- old.\n",
			notes:    map[string]string{"530.md": "- c. **Action:** required. Run it.\n"}},
		{name: "a version is not a bump", bump: "v0.13.0", wantErr: `"v0.13.0" is not patch, minor or major`, local: true},
		{name: "an unknown bump", bump: "Minor", wantErr: `"Minor" is not patch, minor or major`, local: true},
		{name: "Version is not semver", current: "v0.14", notes: map[string]string{"530.md": note}, wantErr: `Version "v0.14" in internal/version/version.go is not of the form`, local: true},
		{name: "tag exists", notes: map[string]string{"530.md": note}, tags: []string{"v0.13.0"}, wantErr: "the tag v0.13.0 exists", local: true},
		{name: "not the default branch", env: []string{"REF_NAME=feature/x"}, wantErr: `started on "feature/x"`, local: true},
		{name: "no Unreleased heading", releases: "# Release notes\n\n## v0.12.0\n\n- old.\n", notes: map[string]string{"530.md": note}, wantErr: `no "## Unreleased" heading`, local: true},
		{name: "no entry under it and no note folder", releases: "# Release notes\n\n## Unreleased\n\n## v0.12.0\n\n- old.\n", wantErr: "nothing to release", local: true},
		{name: "only the pointer and no note folder", wantErr: "nothing to release", local: true},
		{name: "a file that is not a note", notes: map[string]string{"530.md": note, "notes.md": note}, wantErr: `docs/releases.d/ holds "notes.md"`, local: true},
		{name: "a README", notes: map[string]string{"README.md": "about\n"}, wantErr: `holds "README.md"`, local: true},
		{name: "an upper-case suffix", notes: map[string]string{"530-B.md": note}, wantErr: `holds "530-B.md"`, local: true},
		{name: "a leading zero", notes: map[string]string{"0530.md": note}, wantErr: `holds "0530.md"`, local: true},
		{name: "a subdirectory", notes: map[string]string{"530.md": note, "old/1.md": note}, wantErr: `holds "old"`, local: true},
		{name: "a blank note", notes: map[string]string{"530.md": note, "540.md": "\n  \n\t\n"}, wantErr: "the release note docs/releases.d/540.md holds no entry", local: true},
		{name: "an empty note", notes: map[string]string{"540.md": ""}, wantErr: "docs/releases.d/540.md holds no entry", local: true},
		{name: "a note with a TODO", notes: map[string]string{"530.md": note, "540.md": "- b. **Eval:** TODO(#540): the totals.\n"},
			wantErr: "the release note docs/releases.d/540.md still holds a TODO", local: true},
		{name: "a carried entry with a TODO", releases: "# Release notes\n\n## Unreleased\n\n- a. TODO: finish.\n\n## v0.12.0\n\n- old.\n",
			wantErr: `an entry under the "## Unreleased" heading of docs/releases.md still holds a TODO`, local: true},
		{name: "a note about TODOs, and a TODO in an older release", want: "v0.13.0",
			releases: "# Release notes\n\n## Unreleased\n\n## v0.12.0\n\n- old. TODO(#1): never done.\n",
			notes:    map[string]string{"530.md": "- The cut refuses a TODO marker. **Action:** none.\n"}},
		{name: "the default branch is read from the API", env: []string{"DEFAULT_BRANCH="}, notes: map[string]string{"530.md": note},
			answers: map[string]reply{"GET": {200, `{"default_branch":"main"}`}}, want: "v0.13.0"},
		{name: "the default branch cannot be read", env: []string{"DEFAULT_BRANCH="}, notes: map[string]string{"530.md": note},
			answers: map[string]reply{"GET": {500, no}}, wantErr: "read the default branch of o/r: HTTP 500"},
		{name: "main has moved on", notes: map[string]string{"530.md": note},
			answers: map[string]reply{"GET_branches_main": {200, `{"commit":{"id":"abc"}}`}}, wantErr: "main is at abc, this run started on "},
		{name: "the tip cannot be read", notes: map[string]string{"530.md": note},
			answers: map[string]reply{"GET_branches_main": {}}, wantErr: "read the tip of main: HTTP 000"},
		{name: "a CI job is still running", notes: map[string]string{"530.md": note},
			answers: map[string]reply{status: {200, `{"statuses":[{"context":"ci / test (push)","status":"pending"},{"context":"ci / race (push)","status":"success"}]}`}},
			wantErr: "(ci / test (push): pending)"},
		{name: "a CI job failed", notes: map[string]string{"530.md": note},
			answers: map[string]reply{status: {200, `{"statuses":[{"context":"ci / test (push)","status":"failure"}]}`}}, wantErr: "(ci / test (push): failure)"},
		{name: "CI has not started", notes: map[string]string{"530.md": note},
			answers: map[string]reply{status: {200, `{"statuses":[{"context":"image / build (push)","status":"success"}]}`}}, wantErr: "(no job has reported)"},
		{name: "a commit with no status at all", notes: map[string]string{"530.md": note},
			answers: map[string]reply{status: {200, `{"statuses":null}`}}, wantErr: "(no job has reported)"},
		{name: "the CI status cannot be read", notes: map[string]string{"530.md": note},
			answers: map[string]reply{status: {500, no}}, wantErr: "read the CI status of "},
		{name: "the token cannot push to main", notes: map[string]string{"530.md": note},
			answers: map[string]reply{"POST_contents": {403, no}}, wantErr: "commit v0.13.0 to main: HTTP 403"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			bump, current, releases := c.bump, c.current, c.releases
			if bump == "" {
				bump = "minor"
			}
			if current == "" {
				current = "v0.12.3"
			}
			if releases == "" {
				releases = cutPointerMD
			}
			dir := newRepo(t, current, releases)
			addNotes(t, dir, c.notes)
			for _, tag := range c.tags {
				gitIn(t, dir, "tag", tag)
			}
			fake, statusKey := cutPlatform(t, dir)
			for key, a := range c.answers {
				if key == status {
					key = statusKey
				}
				if a.status == 0 { // no answer from the platform at all
					write(t, filepath.Join(fake, key+".status"), "000")
					continue
				}
				answer(t, fake, key, a.status, a.body)
			}
			out, err := runEnv(t, dir, fake, append([]string{"REF_NAME=main", "DEFAULT_BRANCH=main"}, c.env...), "cut.sh", bump)
			if (err != nil) != (c.wantErr != "") || !strings.Contains(out, c.wantErr) || !strings.Contains(out, c.wantLog) {
				t.Fatalf("err = %v, want %q and %q in:\n%s", err, c.wantErr, c.wantLog, out)
			}
			got := calls(t, fake)
			if c.local && got != "" {
				t.Errorf("a refused cut called the platform:\n%s", got)
			}
			if posted := strings.Contains(got, "-X POST"); c.want == "" && posted && !strings.HasPrefix(c.wantErr, "commit ") {
				t.Errorf("a refused cut wrote to the platform:\n%s", got)
			}
			for _, bad := range []string{"/pulls", "/tags", "/releases", "-X DELETE"} {
				if strings.Contains(got, bad) {
					t.Errorf("unexpected %q in calls:\n%s", bad, got)
				}
			}
			if strings.Contains(out, token) || strings.Contains(got, token) {
				t.Errorf("the token leaked:\n%s\n%s", out, got)
			}
			if c.want == "" {
				return
			}
			var commit struct {
				Message string
				Files   []struct{ Content string }
			}
			readJSON(t, filepath.Join(fake, "sent_POST_contents"), &commit)
			versionGo, err := base64.StdEncoding.DecodeString(commit.Files[0].Content)
			if err != nil || commit.Message != "chore(release): "+c.want || !strings.Contains(string(versionGo), "const Version = \""+c.want+"\"\n") {
				t.Errorf("commit %q sets %q (err %v), want %s", commit.Message, versionGo, err, c.want)
			}
		})
	}
}

// TestOnlyTheCutHoldsTheReleaseToken checks that no other workflow names RELEASE_TOKEN, whose user may
// push to main, that the cut does not run with the agents' token, and that only a person starts it.
func TestOnlyTheCutHoldsTheReleaseToken(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(repoRoot(t), ".gitea", "workflows", "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no workflow found: %v", err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		isCut := filepath.Base(f) == "release.yaml"
		if got := strings.Contains(string(raw), "secrets.RELEASE_TOKEN"); got != isCut {
			t.Errorf("%s names RELEASE_TOKEN: %v, want %v", filepath.Base(f), got, isCut)
		}
		if isCut && (strings.Contains(string(raw), "secrets.AI_BOT_TOKEN") || strings.Contains(string(raw), "schedule:")) {
			t.Error("release.yaml runs with the agents' token or on a schedule")
		}
	}
}

// TestCutGathersTheReleaseNotes checks what the cut sends: one commit on the default branch that sets
// Version, adds the release's section below "## Unreleased" (the notes by
// descending issue and then name, then the entries left under the heading), leaves the pointer
// alone under it, deletes the gathered notes at their blobs and names no other file.
// notes.sh reads the section.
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
			fake, _ := cutPlatform(t, dir)
			out, err := runEnv(t, dir, fake, []string{"REF_NAME=main", "DEFAULT_BRANCH=main"}, "cut.sh", "minor")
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
			if commit.Branch != "main" || commit.NewBranch != "" || commit.Message != "chore(release): v0.13.0" || len(commit.Files) != 2+len(c.wantDel) {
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

			// The release job reads the committed section.
			rel := newRepo(t, "v0.13.0", releases)
			gitIn(t, rel, "tag", "v0.12.0")
			gitIn(t, rel, "commit", "-q", "--allow-empty", "-m", "chore(release): v0.13.0")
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
	fake, _ := cutPlatform(t, dir)
	if out, err := runEnv(t, dir, fake, []string{"REF_NAME=main", "DEFAULT_BRANCH=main"}, "cut.sh", "minor"); err != nil {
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
