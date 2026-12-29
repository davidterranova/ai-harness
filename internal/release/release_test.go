// Package release tests the scripts in release/ that the release workflows run (cut.yaml,
// release.yaml, and the release job of image.yaml): the release pull request, the tag decision, the
// tag check, the release notes and changelog, the archives and their publication on the release page
// and in the package registry. The platform is a fake curl on PATH; git repositories are real, in
// temporary directories.
package release

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
)

const token = "s3cr3t-token"

func scriptsDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "release"))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func hasTool(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func needTools(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range append(tools, "sh", "git") {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newRepo makes a repository on main with a version.go holding ver and the given releases.md.
func newRepo(t *testing.T, ver, releases string) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	setVersion(t, dir, ver)
	write(t, filepath.Join(dir, "docs", "releases.md"), releases)
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "initial")
	return dir
}

func setVersion(t *testing.T, dir, ver string) {
	t.Helper()
	write(t, filepath.Join(dir, "internal", "version", "version.go"),
		fmt.Sprintf("package version\n\n// comment\nconst Version = %q\n", ver))
}

// merge makes a merge commit with the given subject on the current branch, from a throwaway branch.
func merge(t *testing.T, dir, subject string) {
	t.Helper()
	cur := gitIn(t, dir, "rev-parse", "--abbrev-ref", "HEAD")
	gitIn(t, dir, "checkout", "-q", "-b", "tmp")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "work")
	gitIn(t, dir, "checkout", "-q", cur)
	gitIn(t, dir, "merge", "-q", "--no-ff", "-m", subject, "tmp")
	gitIn(t, dir, "branch", "-q", "-D", "tmp")
}

// fakeCurl installs a curl that records its arguments in <fake>/calls and answers from files:
// <fake>/<METHOD><path with / ? = & as _>.status and .body. A request to the package registry
// ($SERVER_URL/api/packages/...) is keyed as <METHOD>_pkg_<path>. What a request sends (a
// --data-binary @file or a -T file) is kept in <fake>/sent_<key>.
func fakeCurl(t *testing.T) (fake string) {
	t.Helper()
	fake = t.TempDir()
	write(t, filepath.Join(fake, "bin", "curl"), `#!/bin/sh
cat >/dev/null
echo "$@" >> "$FAKE/calls"
for a; do url=$a; done
data=
while [ $# -gt 0 ]; do
  case $1 in
    -X) method=$2; shift ;;
    -o) out=$2; shift ;;
    --data-binary) data=${2#@}; shift ;;
    -T) data=$2; shift ;;
    -w|-H|-F) shift ;;
  esac
  shift
done
case $url in
  "$SERVER_URL/api/packages/"*) path=/pkg/${url#"$SERVER_URL/api/packages/"} ;;
  *) path=${url#"$API_URL/repos/$REPO"} ;;
esac
key=$(printf '%s%s' "$method" "$path" | tr '/?=&' '____')
if [ -n "$data" ]; then cp "$data" "$FAKE/sent_$key"; fi
if [ -f "$FAKE/$key.body" ]; then cp "$FAKE/$key.body" "$out"; else : > "$out"; fi
if [ -f "$FAKE/$key.status" ]; then cat "$FAKE/$key.status"; else printf 404; fi
`)
	if err := os.Chmod(filepath.Join(fake, "bin", "curl"), 0o755); err != nil {
		t.Fatal(err)
	}
	return fake
}

func answer(t *testing.T, fake, key string, status int, body string) {
	t.Helper()
	write(t, filepath.Join(fake, key+".status"), fmt.Sprint(status))
	write(t, filepath.Join(fake, key+".body"), body)
}

func calls(t *testing.T, fake string) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(fake, "calls"))
	return string(b)
}

// run runs a script of release/ in dir with the fake platform and returns its output.
func run(t *testing.T, dir, fake, script string, args ...string) (string, error) {
	t.Helper()
	return runEnv(t, dir, fake, nil, script, args...)
}

// runEnv is run with more environment variables, which win over the defaults.
func runEnv(t *testing.T, dir, fake string, env []string, script string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("sh", append([]string{filepath.Join(scriptsDir(t), script)}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "PATH="+filepath.Join(fake, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
		"FAKE="+fake, "API_URL=http://forge/api/v1", "SERVER_URL=http://forge", "REPO=o/r", "TOKEN="+token,
		"GITHUB_SHA=", "GIT_CONFIG_GLOBAL=/dev/null"), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestTag(t *testing.T) {
	needTools(t)
	cases := []struct {
		name       string
		version    string
		tags       []string
		status     int // the platform's answer to the tag creation
		wantErr    string
		wantLog    string
		wantCreate bool
	}{
		{name: "new version", version: "v0.13.0", tags: []string{"v0.9.0", "v0.12.0"}, status: 201, wantLog: "created tag v0.13.0", wantCreate: true},
		{name: "first release", version: "v0.1.0", status: 201, wantLog: "created tag v0.1.0", wantCreate: true},
		{name: "tag exists", version: "v0.12.0", tags: []string{"v0.12.0"}, wantLog: "tag v0.12.0 exists"},
		{name: "no leading v", version: "0.13.0", tags: []string{"v0.12.0"}, wantErr: `"0.13.0"`},
		{name: "pre-release", version: "v0.13.0-rc.1", tags: []string{"v0.12.0"}, wantErr: `"v0.13.0-rc.1"`},
		{name: "no version", version: "", wantErr: "not of the form"},
		{name: "below the highest", version: "v0.11.5", tags: []string{"v0.9.0", "v0.12.0"}, wantErr: "v0.11.5 is not above the highest tag v0.12.0"},
		{name: "numeric order, not text", version: "v0.9.1", tags: []string{"v0.12.0"}, wantErr: "not above the highest tag v0.12.0"},
		{name: "another run made it", version: "v0.13.0", status: 409, wantLog: "created by another run", wantCreate: true},
		{name: "the token cannot tag", version: "v0.13.0", status: 403, wantErr: "HTTP 403", wantCreate: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := newRepo(t, c.version, "")
			for _, tag := range c.tags {
				gitIn(t, dir, "tag", tag)
			}
			fake := fakeCurl(t)
			if c.status != 0 {
				answer(t, fake, "POST_tags", c.status, `{"message":"platform says no"}`)
			}
			out, err := run(t, dir, fake, "tag.sh")
			if (err != nil) != (c.wantErr != "") || !strings.Contains(out, c.wantErr) || !strings.Contains(out, c.wantLog) {
				t.Fatalf("err = %v, want %q and %q in:\n%s", err, c.wantErr, c.wantLog, out)
			}
			got := calls(t, fake)
			if (got != "") != c.wantCreate {
				t.Errorf("calls = %q, want a tag creation: %v", got, c.wantCreate)
			}
			if c.wantCreate && !strings.Contains(got, "/repos/o/r/tags") {
				t.Errorf("calls = %q, want one to /repos/o/r/tags", got)
			}
			if strings.Contains(out, token) || strings.Contains(got, token) {
				t.Errorf("the token leaked:\n%s\n%s", out, got)
			}
		})
	}
}

func TestTagSendsTheCommit(t *testing.T) {
	needTools(t)
	dir := newRepo(t, "v0.13.0", "")
	fake := fakeCurl(t)
	answer(t, fake, "POST_tags", 201, "{}")
	cmd := exec.Command("sh", filepath.Join(scriptsDir(t), "tag.sh"))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(fake, "bin")+":"+os.Getenv("PATH"), "FAKE="+fake,
		"API_URL=http://forge/api/v1", "REPO=o/r", "TOKEN="+token, "GITHUB_SHA=abc123")
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "on abc123") {
		t.Fatalf("err = %v:\n%s", err, out)
	}
}

func TestCheck(t *testing.T) {
	needTools(t)
	dir := newRepo(t, "v0.13.0", "")
	fake := fakeCurl(t)
	if out, err := run(t, dir, fake, "check.sh", "v0.13.0"); err != nil {
		t.Errorf("matching tag: %v\n%s", err, out)
	}
	out, err := run(t, dir, fake, "check.sh", "v9.9.9")
	if err == nil || !strings.Contains(out, "v9.9.9") || !strings.Contains(out, "v0.13.0") {
		t.Errorf("tag v9.9.9 on Version v0.13.0: err = %v, want both values named:\n%s", err, out)
	}
}

const releasesMD = `# Release notes

## Unreleased (next after v0.13.0)

- not yet.

## v0.13.0

- **Archives.** See [usage](usage.md#ticket-budget), [Upgrading](onboarding.md#upgrading), [the plan](plans/x.md), the [readme](../README.md), [site](https://example.com/a) and [here](#top).

Second paragraph.

## v0.12.0

- old.
`

func TestNotes(t *testing.T) {
	needTools(t)
	fake := fakeCurl(t)
	t.Run("section with links and changelog", func(t *testing.T) {
		dir := newRepo(t, "v0.13.0", releasesMD)
		gitIn(t, dir, "tag", "v0.12.0")
		merge(t, dir, "Merge pull request 'feat(dispatch): cap the budget' (#171) from ai/171 into main")
		merge(t, dir, "Merge pull request 'chore(harness): use feature@8' (#191) from chore/x into main")
		merge(t, dir, "Merge pull request 'docs: say more' (#190) from docs/x into main")
		merge(t, dir, "Merge pull request 'test(x): cover y' (#189) from test/x into main")
		// A feature branch: its parts merge into it, and it merges into main once.
		gitIn(t, dir, "checkout", "-q", "-b", "feature/173")
		merge(t, dir, "Merge pull request 'feat(x): part one' (#176) from ai/176 into feature/173")
		gitIn(t, dir, "checkout", "-q", "main")
		gitIn(t, dir, "merge", "-q", "--no-ff", "-m", "Merge pull request 'Changes requested on a parent pull request open a fix part' (#175) from feature/173 into main", "feature/173")
		merge(t, dir, "Merge pull request 'fix: it's (#7) done' (#192) from ai/186 into main")
		gitIn(t, dir, "tag", "v0.13.0")

		out, err := run(t, dir, fake, "notes.sh", "v0.13.0")
		if err != nil {
			t.Fatalf("notes.sh: %v\n%s", err, out)
		}
		if !strings.HasPrefix(out, "- **Archives.** See [usage](http://forge/o/r/src/tag/v0.13.0/docs/usage.md#ticket-budget)") {
			t.Errorf("the description does not start with the section body:\n%s", out)
		}
		for _, want := range []string{
			"[Upgrading](http://forge/o/r/src/tag/v0.13.0/docs/onboarding.md#upgrading)",
			"[the plan](http://forge/o/r/src/tag/v0.13.0/docs/plans/x.md)",
			"[readme](http://forge/o/r/src/tag/v0.13.0/README.md)",
			"[site](https://example.com/a)",
			"[here](#top)",
			"Second paragraph.",
			"## Runner image\n\n- `forge/ai-bot/harness-runner:v0.13.0`\n- `forge/ai-bot/harness-runner:v0.13.0-go`\n",
			"## Changes since v0.12.0",
			"- feat(dispatch): cap the budget ([#171](http://forge/o/r/pulls/171))",
			"- Changes requested on a parent pull request open a fix part ([#175](http://forge/o/r/pulls/175))",
			"- fix: it's (#7) done ([#192](http://forge/o/r/pulls/192))",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in:\n%s", want, out)
			}
		}
		if s, i, c := strings.Index(out, "Second paragraph."), strings.Index(out, "## Runner image"), strings.Index(out, "## Changes since"); s >= i || i >= c {
			t.Errorf("want the section, then the image tags, then the changelog; at %d, %d, %d in:\n%s", s, i, c, out)
		}
		for _, bad := range []string{"#191", "#190", "#189", "#176", "not yet", "- old.", "## v0.13.0"} {
			if strings.Contains(out, bad) {
				t.Errorf("unexpected %q in:\n%s", bad, out)
			}
		}
	})

	t.Run("nothing but chore and docs", func(t *testing.T) {
		dir := newRepo(t, "v0.13.0", releasesMD)
		gitIn(t, dir, "tag", "v0.12.0")
		merge(t, dir, "Merge pull request 'chore(release): v0.13.0' (#161) from chore/r into main")
		merge(t, dir, "Merge pull request 'docs!: reword' (#162) from docs/r into main")
		gitIn(t, dir, "tag", "v0.13.0")
		out, err := run(t, dir, fake, "notes.sh", "v0.13.0")
		if err != nil || !strings.Contains(out, "No feature or fix since v0.12.0.") {
			t.Errorf("err = %v, want the empty changelog line in:\n%s", err, out)
		}
	})

	t.Run("the section is missing", func(t *testing.T) {
		dir := newRepo(t, "v0.14.0", releasesMD)
		out, err := run(t, dir, fake, "notes.sh", "v0.14.0")
		if err == nil || !strings.Contains(out, `no "## v0.14.0" section`) {
			t.Errorf("err = %v, want the missing section named in:\n%s", err, out)
		}
	})
}

func TestPackage(t *testing.T) {
	needTools(t, "go", "tar")
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "dist")
	target := runtime.GOOS + "/" + runtime.GOARCH
	cmd := exec.Command("sh", filepath.Join(scriptsDir(t), "package.sh"), version.Version, out)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "TARGETS="+target)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("package.sh: %v\n%s", err, b)
	} else if !strings.Contains(string(b), "sha256") {
		t.Errorf("the log has no checksum:\n%s", b)
	}

	name := fmt.Sprintf("harness_%s_%s_%s", version.Version, runtime.GOOS, runtime.GOARCH)
	sums, err := os.ReadFile(filepath.Join(out, fmt.Sprintf("harness_%s_checksums.txt", version.Version)))
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(sums))
	if len(fields) != 4 || len(fields[0]) != 64 || fields[1] != name+".tar.gz" || len(fields[2]) != 64 || fields[3] != "install.sh" {
		t.Errorf("checksums = %q, want the archive %s.tar.gz, then install.sh, each with its SHA-256", sums, name)
	}
	installed, err := os.ReadFile(filepath.Join(out, "install.sh"))
	if err != nil {
		t.Fatalf("the release does not hold install.sh: %v", err)
	}
	if source, _ := os.ReadFile(filepath.Join(scriptsDir(t), "install.sh")); !bytes.Equal(installed, source) {
		t.Error("the install.sh of the release is not release/install.sh")
	}
	if _, err := exec.LookPath("sha256sum"); err == nil {
		check := exec.Command("sha256sum", "-c", fmt.Sprintf("harness_%s_checksums.txt", version.Version))
		check.Dir = out
		if b, err := check.CombinedOutput(); err != nil {
			t.Errorf("sha256sum -c: %v\n%s", err, b)
		}
	}

	// Extracted in an empty directory, with no HARNESS_HOME, the binary finds the archive's catalog.
	empty := t.TempDir()
	if b, err := exec.Command("tar", "-xzf", filepath.Join(out, name+".tar.gz"), "-C", empty).CombinedOutput(); err != nil {
		t.Fatalf("tar: %v\n%s", err, b)
	}
	top := filepath.Join(empty, name)
	notes, err := os.ReadFile(filepath.Join(top, "harness", "releases.md"))
	if err != nil {
		t.Fatalf("the archive does not hold the release notes: %v", err)
	}
	if source, _ := os.ReadFile(filepath.Join(root, "docs", "releases.md")); !bytes.Equal(notes, source) {
		t.Error("harness/releases.md of the archive is not docs/releases.md")
	}
	project := filepath.Join(t.TempDir(), "project.yaml")
	write(t, project, "workflows:\n  default: feature\n  enabled: { feature: 4 }\n")
	env := []string{}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "HARNESS_HOME=") {
			env = append(env, e)
		}
	}
	for _, args := range [][]string{{"version"}, {"validate", "--project", project}} {
		c := exec.Command(filepath.Join(top, "bin", "harness"), args...)
		c.Dir = top
		c.Env = env
		b, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("bin/harness %v: %v\n%s", args, err, b)
		}
		if args[0] == "version" && strings.TrimSpace(string(b)) != version.Version {
			t.Errorf("harness version = %q, want %q", b, version.Version)
		}
	}

	t.Run("install.sh installs it", func(t *testing.T) {
		needTools(t, "awk", "mktemp", "bash")
		m := newMachine(t)
		served := filepath.Join(m.srv, "dl.test", "releases", version.Version)
		files, err := os.ReadDir(out)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			b, err := os.ReadFile(filepath.Join(out, f.Name()))
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(served, f.Name()), string(b))
		}
		fakeClaudeInstaller(t, m, claudeInstallerBody)
		// A claude on the host's PATH at the pinned version would make install.sh skip the installer.
		writeClaude(t, m, "0.0.0")
		unameS, unameM := map[string]string{"linux": "Linux", "darwin": "Darwin"}[runtime.GOOS], map[string]string{"amd64": "x86_64", "arm64": "arm64"}[runtime.GOARCH]
		prefix := t.TempDir()
		_, stderr, err := m.set("FAKE_OS="+unameS, "FAKE_ARCH="+unameM, "HARNESS_CLAUDE_INSTALLER_URL=http://claude.test/install.sh").
			run("--claude", "--prefix", prefix, version.Version)
		if err != nil {
			t.Fatalf("install.sh: %v\n%s", err, stderr)
		}
		dir := filepath.Join(prefix, "ai-harness", version.Version)
		got, err := exec.Command(filepath.Join(dir, "bin", "harness"), "version").Output()
		if err != nil || strings.TrimSpace(string(got)) != version.Version {
			t.Errorf("installed harness version = %q, %v, want %s", got, err, version.Version)
		}
		pinned := repoFile(t, "harness", "claude.yaml")
		args, _ := os.ReadFile(filepath.Join(m.fake, "installer-args"))
		if want := strings.TrimSpace(string(args)); !strings.Contains(pinned, "version: "+want) || want == "" {
			t.Errorf("the Claude installer was given %q, want the version pinned in claude.yaml", args)
		}
	})
}

func TestPublish(t *testing.T) {
	needTools(t, "jq")
	dist := t.TempDir()
	write(t, filepath.Join(dist, "a.tar.gz"), "a")
	write(t, filepath.Join(dist, "install.sh"), "i")
	write(t, filepath.Join(dist, "sums.txt"), "s")
	notes := filepath.Join(t.TempDir(), "notes.md")
	write(t, notes, "the notes\n")

	t.Run("new release", func(t *testing.T) {
		fake := fakeCurl(t)
		answer(t, fake, "GET_releases_tags_v1.0.0", 404, `{}`)
		answer(t, fake, "POST_releases", 201, `{"id":9}`)
		answer(t, fake, "GET_releases_9_assets", 200, `[]`)
		answer(t, fake, "POST_releases_9_assets_name_a.tar.gz", 201, `{}`)
		answer(t, fake, "POST_releases_9_assets_name_install.sh", 201, `{}`)
		answer(t, fake, "POST_releases_9_assets_name_sums.txt", 201, `{}`)
		out, err := run(t, t.TempDir(), fake, "publish.sh", "v1.0.0", notes, dist)
		if err != nil || !strings.Contains(out, "http://forge/o/r/releases/tag/v1.0.0") {
			t.Fatalf("err = %v:\n%s", err, out)
		}
		got := calls(t, fake)
		for _, want := range []string{"-X POST", "/releases/9/assets?name=a.tar.gz", "/releases/9/assets?name=install.sh", "/releases/9/assets?name=sums.txt"} {
			if !strings.Contains(got, want) {
				t.Errorf("calls miss %q:\n%s", want, got)
			}
		}
		if strings.Contains(got, token) || strings.Contains(out, token) {
			t.Error("the token leaked")
		}
	})

	t.Run("rerun completes the release and replaces an asset", func(t *testing.T) {
		fake := fakeCurl(t)
		answer(t, fake, "GET_releases_tags_v1.0.0", 200, `{"id":7}`)
		answer(t, fake, "PATCH_releases_7", 200, `{}`)
		answer(t, fake, "GET_releases_7_assets", 200, `[{"id":3,"name":"a.tar.gz"},{"id":4,"name":"other"}]`)
		answer(t, fake, "DELETE_releases_7_assets_3", 204, ``)
		answer(t, fake, "POST_releases_7_assets_name_a.tar.gz", 201, `{}`)
		answer(t, fake, "POST_releases_7_assets_name_install.sh", 201, `{}`)
		answer(t, fake, "POST_releases_7_assets_name_sums.txt", 201, `{}`)
		if out, err := run(t, t.TempDir(), fake, "publish.sh", "v1.0.0", notes, dist); err != nil {
			t.Fatalf("err = %v:\n%s", err, out)
		}
		got := calls(t, fake)
		if !strings.Contains(got, "-X DELETE") || !strings.Contains(got, "/assets/3") || strings.Contains(got, "/assets/4") {
			t.Errorf("want only asset 3 replaced:\n%s", got)
		}
		if strings.Contains(got, "-X POST -o") && strings.Contains(got, "/repos/o/r/releases ") {
			t.Errorf("a second release was created:\n%s", got)
		}
	})

	t.Run("an upload fails", func(t *testing.T) {
		fake := fakeCurl(t)
		answer(t, fake, "GET_releases_tags_v1.0.0", 404, `{}`)
		answer(t, fake, "POST_releases", 201, `{"id":9}`)
		answer(t, fake, "GET_releases_9_assets", 200, `[]`)
		answer(t, fake, "POST_releases_9_assets_name_a.tar.gz", 500, `{"message":"boom"}`)
		out, err := run(t, t.TempDir(), fake, "publish.sh", "v1.0.0", notes, dist)
		if err == nil || !strings.Contains(out, "HTTP 500") || strings.Contains(out, token) {
			t.Errorf("err = %v, want the platform's error without the token:\n%s", err, out)
		}
	})
}
