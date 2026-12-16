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
			cmd := exec.Command(filepath.Join(bin, "go"), c.args...)
			cmd.Dir = t.TempDir()
			cmd.Env = append(os.Environ(), "FAKE="+fake, "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
			b, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(b), "missing argument "+c.want) {
				t.Errorf("err = %v, want the missing argument %s named:\n%s", err, c.want, b)
			}
		})
	}
	cmd := exec.Command(filepath.Join(bin, "go"), "build", "-trimpath", "-ldflags=-s -w", "-o", "x", "./cmd/harness")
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

- **A thing.** See [usage](usage.md).

## v0.12.0

- old.
`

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
		{name: "no entry under it", version: "v0.13.0", releases: "# Release notes\n\n## Unreleased (next after v0.12.0)\n\n## v0.12.0\n\n- old.\n", wantErr: "has no entry"},
		{name: "an open pull request exists", version: "v0.13.0", wantAPI: true, wantLog: "already open: http://forge/o/r/pulls/9",
			answers: map[string][2]int{pulls: {200}}, bodies: map[string]string{pulls: openPR}, noCall: []string{"contents", "-X DELETE"}},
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

// TestCutCommitsOnlyTheVersionAndTheHeading checks what the cut sends: one commit on a new branch
// from the default branch, changing Version and the Unreleased heading and nothing else, and a
// pull request titled for the release whose description is the section.
func TestCutCommitsOnlyTheVersionAndTheHeading(t *testing.T) {
	needTools(t, "jq", "base64")
	dir := newRepo(t, "v0.12.0", cutReleasesMD)
	fake := fakeCurl(t)
	answer(t, fake, "GET_pulls_state_open_limit_50_page_1", 200, `[{"head":{"ref":"release/v0.14.0"},"html_url":"x"}]`)
	answer(t, fake, "GET_pulls_state_open_limit_50_page_2", 200, `[]`)
	answer(t, fake, "POST_contents", 201, `{}`)
	answer(t, fake, "POST_pulls", 201, `{"html_url":"http://forge/o/r/pulls/10"}`)
	if out, err := runEnv(t, dir, fake, []string{"REF_NAME=main", "DEFAULT_BRANCH=main"}, "cut.sh", "v0.13.0"); err != nil {
		t.Fatalf("cut.sh: %v\n%s", err, out)
	}

	var commit struct {
		Branch    string `json:"branch"`
		NewBranch string `json:"new_branch"`
		Message   string
		Files     []struct{ Path, Sha, Content string }
	}
	readJSON(t, filepath.Join(fake, "sent_POST_contents"), &commit)
	if commit.Branch != "main" || commit.NewBranch != "release/v0.13.0" || commit.Message != "chore(release): v0.13.0" || len(commit.Files) != 2 {
		t.Fatalf("commit = %+v", commit)
	}
	wantVersion := "package version\n\n// comment\nconst Version = \"v0.13.0\"\n"
	wantReleases := strings.Replace(cutReleasesMD, "## Unreleased (next after v0.12.0)", "## v0.13.0", 1)
	for i, want := range []string{wantVersion, wantReleases} {
		f := commit.Files[i]
		got, err := base64.StdEncoding.DecodeString(f.Content)
		if err != nil || string(got) != want {
			t.Errorf("%s = %q (err %v), want %q", f.Path, got, err, want)
		}
		if blob := gitIn(t, dir, "rev-parse", "HEAD:"+f.Path); f.Sha != blob {
			t.Errorf("%s sha = %s, want the blob %s of the tip", f.Path, f.Sha, blob)
		}
	}

	var pr struct{ Title, Head, Base, Body string }
	readJSON(t, filepath.Join(fake, "sent_POST_pulls"), &pr)
	if pr.Title != "chore(release): v0.13.0" || pr.Head != "release/v0.13.0" || pr.Base != "main" || strings.TrimSpace(pr.Body) != "- **A thing.** See [usage](usage.md)." {
		t.Errorf("pull request = %+v", pr)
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
