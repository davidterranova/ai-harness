package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The tests of install.sh serve a release from a directory through a fake curl: a URL
// http://dl.test/releases/<version>/<file> is the file <srv>/dl.test/releases/<version>/<file>, and
// a file that is not there is curl's exit 22. uname is faked too. The archives are real, small
// tar.gz files holding a fake bin/harness.

const (
	instVersion = "v1.2.3"
	instBase    = "http://dl.test/releases"
	pinnedCLI   = "2.1.339"
)

var allTargets = [][2]string{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"}}

// fakeHarness answers what install.sh asks of the binary, and says which archive it came from.
func fakeHarness(version, os, arch string) string {
	return fmt.Sprintf(`#!/bin/sh
case "$1" in
  version) echo %s ;;
  claude-version)
    v=$(cat "$HARNESS_HOME/cli-version" 2>/dev/null)
    [ -n "$v" ] || { echo "claude.yaml: cli.version is not set" >&2; exit 1; }
    echo "$v" ;;
  platform) echo %s/%s ;;
esac
`, version, os, arch)
}

// tarGz builds an archive of name/bin/harness, name/harness/cli-version and name/harness/claude.yaml.
func tarGz(t *testing.T, name, harness, cli string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	add := func(path string, mode int64, body string) {
		if err := tw.WriteHeader(&tar.Header{Name: path, Mode: mode, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	add(name+"/bin/harness", 0o755, harness)
	add(name+"/harness/claude.yaml", 0o644, "cli:\n  version: "+cli+"\n")
	add(name+"/harness/cli-version", 0o644, cli+"\n")
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// release is a served release: its files by name, under <srv>/dl.test/releases/<version>/.
type release struct {
	dir     string // the directory that holds the files of the version
	sums    string // the checksum file's digest
	version string
}

// publishRelease writes the archives of every target and the checksum file, like package.sh does.
func publishRelease(t *testing.T, srv, host, version, cli string) release {
	t.Helper()
	dir := filepath.Join(srv, host, "releases", version)
	var lines strings.Builder
	for _, tg := range allTargets {
		name := fmt.Sprintf("harness_%s_%s_%s", version, tg[0], tg[1])
		b := tarGz(t, name, fakeHarness(version, tg[0], tg[1]), cli)
		write(t, filepath.Join(dir, name+".tar.gz"), string(b))
		fmt.Fprintf(&lines, "%s  %s.tar.gz\n", digest(b), name)
	}
	installLine := digest([]byte("install"))
	fmt.Fprintf(&lines, "%s  install.sh\n", installLine)
	sums := fmt.Sprintf("harness_%s_checksums.txt", version)
	write(t, filepath.Join(dir, sums), lines.String())
	return release{dir: dir, sums: digest([]byte(lines.String())), version: version}
}

func (r release) archive(os, arch string) string {
	return filepath.Join(r.dir, fmt.Sprintf("harness_%s_%s_%s.tar.gz", r.version, os, arch))
}

func (r release) sumsFile() string {
	return filepath.Join(r.dir, fmt.Sprintf("harness_%s_checksums.txt", r.version))
}

// installEnv is a machine for install.sh: a fake curl and uname, an empty home and temp directory.
type installEnv struct {
	t     *testing.T
	fake  string
	srv   string
	home  string
	tmp   string
	bin   string
	extra []string
}

// newInstallEnv is newMachine for a test that can run beside the others.
func newInstallEnv(t *testing.T) *installEnv {
	t.Helper()
	t.Parallel()
	return newMachine(t)
}

func newMachine(t *testing.T) *installEnv {
	t.Helper()
	needTools(t, "tar", "awk", "mktemp")
	e := &installEnv{t: t, fake: t.TempDir(), srv: t.TempDir(), home: t.TempDir(), tmp: t.TempDir()}
	e.bin = filepath.Join(e.fake, "bin")
	script := func(name, body string) {
		write(t, filepath.Join(e.bin, name), "#!/bin/sh\n"+body)
		if err := os.Chmod(filepath.Join(e.bin, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A config given with -K (the way install.sh sends a header) is recorded beside the URL it was
	// for, in $FAKE/configs, apart from the arguments in $FAKE/calls: a token must be in the first
	// and never in the second.
	script("curl", `echo "$*" >> "$FAKE/calls"
for a; do url=$a; done
cfg=
while [ $# -gt 0 ]; do
  case $1 in -o) out=$2; shift ;; -K|--config) cfg=$2; shift ;; esac
  shift
done
if [ "$cfg" = "-" ]; then body=$(cat); elif [ -n "$cfg" ]; then body=$(cat "$cfg"); else body=; fi
printf '%s\t%s\n' "$url" "$body" >> "$FAKE/configs"
f="$FAKE_SRV/${url#*://}"
[ -f "$f" ] || exit 22
cp "$f" "$out"
`)
	script("uname", `case "$1" in -s) echo "${FAKE_OS:-Linux}" ;; -m) echo "${FAKE_ARCH:-x86_64}" ;; esac
`)
	return e
}

func (e *installEnv) set(kv ...string) *installEnv { e.extra = append(e.extra, kv...); return e }

// run runs install.sh and returns what it wrote to stdout and stderr.
func (e *installEnv) run(args ...string) (stdout, stderr string, err error) {
	e.t.Helper()
	cmd := exec.Command("sh", append([]string{filepath.Join(scriptsDir(e.t), "install.sh")}, args...)...)
	cmd.Dir = e.t.TempDir()
	env := []string{}
	for _, kv := range os.Environ() {
		switch strings.SplitN(kv, "=", 2)[0] {
		case "GITHUB_PATH", "GITHUB_ENV", "RUNNER_TOOL_CACHE", "XDG_DATA_HOME", "HARNESS_HOME", "HARNESS_SHA256SUMS",
			"HARNESS_DOWNLOAD_URL", "HARNESS_CLAUDE_INSTALLER_URL", "HOME", "PATH", "TMPDIR":
		default:
			env = append(env, kv)
		}
	}
	env = append(env, "PATH="+e.bin+string(os.PathListSeparator)+os.Getenv("PATH"), "HOME="+e.home, "TMPDIR="+e.tmp,
		"FAKE="+e.fake, "FAKE_SRV="+e.srv, "HARNESS_DOWNLOAD_URL="+instBase, "HARNESS_RETRY_SLEEP=0")
	cmd.Env = append(env, e.extra...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
	return out.String(), errb.String(), err
}

func (e *installEnv) calls() string { return calls(e.t, e.fake) }

// downloads counts the files fetched from the release server.
func (e *installEnv) downloads() int { return strings.Count(e.calls(), "dl.test") }

// noLeftovers checks that install.sh left no temporary file or half-made install behind.
func (e *installEnv) noLeftovers(prefix string) {
	e.t.Helper()
	if entries, _ := os.ReadDir(e.tmp); len(entries) != 0 {
		e.t.Errorf("temporary files left in $TMPDIR: %v", entries)
	}
	if entries, _ := os.ReadDir(filepath.Join(prefix, "ai-harness")); len(entries) != 0 {
		e.t.Errorf("something is installed under %s: %v", prefix, entries)
	}
}

func (e *installEnv) installDir(prefix string) string {
	return filepath.Join(prefix, "ai-harness", instVersion)
}

func (e *installEnv) harness(prefix string, args ...string) string {
	e.t.Helper()
	cmd := exec.Command(filepath.Join(e.installDir(prefix), "bin", "harness"), args...)
	cmd.Env = append(os.Environ(), "HARNESS_HOME="+filepath.Join(e.installDir(prefix), "harness"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		e.t.Fatalf("harness %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestInstallPicksTheArchiveOfTheMachine(t *testing.T) {
	cases := []struct{ uname, machine, os, arch string }{
		{"Linux", "x86_64", "linux", "amd64"},
		{"Linux", "amd64", "linux", "amd64"},
		{"Linux", "aarch64", "linux", "arm64"},
		{"Linux", "arm64", "linux", "arm64"},
		{"Darwin", "x86_64", "darwin", "amd64"},
		{"Darwin", "arm64", "darwin", "arm64"},
	}
	for _, c := range cases {
		t.Run(c.uname+"/"+c.machine, func(t *testing.T) {
			e := newInstallEnv(t)
			publishRelease(t, e.srv, "dl.test", instVersion, pinnedCLI)
			prefix := t.TempDir()
			if _, stderr, err := e.set("FAKE_OS="+c.uname, "FAKE_ARCH="+c.machine).run("--prefix", prefix, instVersion); err != nil {
				t.Fatalf("install.sh: %v\n%s", err, stderr)
			}
			if got := e.harness(prefix, "platform"); got != c.os+"/"+c.arch {
				t.Errorf("installed the archive of %s, want %s/%s", got, c.os, c.arch)
			}
			if want := fmt.Sprintf("%s/%s/harness_%s_%s_%s.tar.gz", instBase, instVersion, instVersion, c.os, c.arch); !strings.Contains(e.calls(), want) {
				t.Errorf("curl calls miss %s:\n%s", want, e.calls())
			}
			if !strings.Contains(e.calls(), "--retry 3") || !strings.Contains(e.calls(), "-fsSL") {
				t.Errorf("curl is not called with -fsSL --retry 3:\n%s", e.calls())
			}
			if got := e.harness(prefix, "version"); got != instVersion {
				t.Errorf("version = %q", got)
			}
		})
	}
}

func TestInstallRefusesAMachineItHasNoReleaseFor(t *testing.T) {
	cases := []struct{ uname, machine, want string }{
		{"FreeBSD", "x86_64", "unsupported operating system FreeBSD"},
		{"MINGW64_NT-10.0", "x86_64", "unsupported operating system MINGW64_NT-10.0"},
		{"Linux", "riscv64", "unsupported architecture riscv64"},
		{"Linux", "i686", "unsupported architecture i686"},
	}
	for _, c := range cases {
		t.Run(c.uname+"/"+c.machine, func(t *testing.T) {
			e := newInstallEnv(t)
			publishRelease(t, e.srv, "dl.test", instVersion, pinnedCLI)
			prefix := t.TempDir()
			_, stderr, err := e.set("FAKE_OS="+c.uname, "FAKE_ARCH="+c.machine).run("--prefix", prefix, instVersion)
			if err == nil || !strings.Contains(stderr, c.want) {
				t.Fatalf("err = %v, want %q in:\n%s", err, c.want, stderr)
			}
			if e.calls() != "" {
				t.Errorf("curl was called:\n%s", e.calls())
			}
			e.noLeftovers(prefix)
		})
	}
}

func TestInstallUsage(t *testing.T) {
	cases := map[string][]string{
		"no version":        {},
		"two versions":      {"v1.2.3", "v1.2.4"},
		"unknown flag":      {"--force", "v1.2.3"},
		"prefix without it": {"v1.2.3", "--prefix"},
		"no leading v":      {"1.2.3"},
		"a path":            {"v1.2.3/../../x"},
		"pre-release":       {"v1.2.3-rc.1"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			e := newInstallEnv(t)
			_, stderr, err := e.run(args...)
			if err == nil || !strings.Contains(stderr, "install:") {
				t.Fatalf("err = %v, want a message in:\n%s", err, stderr)
			}
			if e.calls() != "" {
				t.Errorf("curl was called:\n%s", e.calls())
			}
		})
	}
}

func TestInstallRefusesABadDownload(t *testing.T) {
	cases := []struct {
		name   string
		break_ func(t *testing.T, r release)
		want   string
	}{
		{"archive does not match its checksum", func(t *testing.T, r release) {
			write(t, r.archive("linux", "amd64"), "not the archive that was summed")
		}, "harness_v1.2.3_linux_amd64.tar.gz does not match its checksum"},
		{"checksum file has no line for it", func(t *testing.T, r release) {
			write(t, r.sumsFile(), "abc  harness_v1.2.3_darwin_arm64.tar.gz\n")
		}, "has no line for harness_v1.2.3_linux_amd64.tar.gz"},
		{"archive is missing", func(t *testing.T, r release) {
			if err := os.Remove(r.archive("linux", "amd64")); err != nil {
				t.Fatal(err)
			}
		}, "download http://dl.test/releases/v1.2.3/harness_v1.2.3_linux_amd64.tar.gz failed"},
		{"checksum file is missing", func(t *testing.T, r release) {
			if err := os.Remove(r.sumsFile()); err != nil {
				t.Fatal(err)
			}
		}, "download http://dl.test/releases/v1.2.3/harness_v1.2.3_checksums.txt failed"},
		{"archive is not a tar.gz", func(t *testing.T, r release) {
			b := []byte("plain text")
			write(t, r.archive("linux", "amd64"), string(b))
			sums, _ := os.ReadFile(r.sumsFile())
			lines := strings.Split(string(sums), "\n")
			lines[0] = digest(b) + "  harness_v1.2.3_linux_amd64.tar.gz"
			write(t, r.sumsFile(), strings.Join(lines, "\n"))
		}, "unpack harness_v1.2.3_linux_amd64.tar.gz failed"},
		{"binary reports another version", func(t *testing.T, r release) {
			name := "harness_v1.2.3_linux_amd64"
			b := tarGz(t, name, fakeHarness("v9.9.9", "linux", "amd64"), pinnedCLI)
			write(t, r.archive("linux", "amd64"), string(b))
			sums, _ := os.ReadFile(r.sumsFile())
			lines := strings.Split(string(sums), "\n")
			lines[0] = digest(b) + "  " + name + ".tar.gz"
			write(t, r.sumsFile(), strings.Join(lines, "\n"))
		}, "does not report v1.2.3"},
		{"archive without the binary", func(t *testing.T, r release) {
			name := "harness_v1.2.3_linux_amd64"
			b := tarGz(t, "other", fakeHarness(instVersion, "linux", "amd64"), pinnedCLI)
			write(t, r.archive("linux", "amd64"), string(b))
			sums, _ := os.ReadFile(r.sumsFile())
			lines := strings.Split(string(sums), "\n")
			lines[0] = digest(b) + "  " + name + ".tar.gz"
			write(t, r.sumsFile(), strings.Join(lines, "\n"))
		}, "does not hold harness_v1.2.3_linux_amd64/bin/harness"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newInstallEnv(t)
			c.break_(t, publishRelease(t, e.srv, "dl.test", instVersion, pinnedCLI))
			prefix := t.TempDir()
			stdout, stderr, err := e.run("--prefix", prefix, instVersion)
			if err == nil || !strings.Contains(stderr, c.want) {
				t.Fatalf("err = %v, want %q in:\n%s", err, c.want, stderr)
			}
			if stdout != "" {
				t.Errorf("a failed install printed profile lines: %q", stdout)
			}
			e.noLeftovers(prefix)
		})
	}
}

func TestInstallChecksTheChecksumFileAgainstThePin(t *testing.T) {
	t.Run("a match installs", func(t *testing.T) {
		e := newInstallEnv(t)
		r := publishRelease(t, e.srv, "dl.test", instVersion, pinnedCLI)
		if _, stderr, err := e.set("HARNESS_SHA256SUMS="+strings.ToUpper(r.sums)).run("--prefix", t.TempDir(), instVersion); err != nil {
			t.Fatalf("err = %v\n%s", err, stderr)
		}
	})
	t.Run("a mismatch is refused before the archive is fetched", func(t *testing.T) {
		e := newInstallEnv(t)
		publishRelease(t, e.srv, "dl.test", instVersion, pinnedCLI)
		prefix := t.TempDir()
		_, stderr, err := e.set("HARNESS_SHA256SUMS="+digest([]byte("another release"))).run("--prefix", prefix, instVersion)
		if err == nil || !strings.Contains(stderr, "harness_v1.2.3_checksums.txt does not match HARNESS_SHA256SUMS") {
			t.Fatalf("err = %v, want the checksum file named in:\n%s", err, stderr)
		}
		if strings.Contains(e.calls(), ".tar.gz") {
			t.Errorf("the archive was fetched:\n%s", e.calls())
		}
		e.noLeftovers(prefix)
	})
}

func TestInstallReusesAnInstall(t *testing.T) {
	setup := func(t *testing.T) (*installEnv, release, string) {
		e := newInstallEnv(t)
		r := publishRelease(t, e.srv, "dl.test", instVersion, pinnedCLI)
		prefix := t.TempDir()
		if _, stderr, err := e.run("--prefix", prefix, instVersion); err != nil {
			t.Fatalf("first install: %v\n%s", err, stderr)
		}
		return e, r, prefix
	}
	t.Run("nothing is downloaded the second time", func(t *testing.T) {
		e, _, prefix := setup(t)
		first := e.downloads()
		stdout, stderr, err := e.run("--prefix", prefix, instVersion)
		if err != nil || e.downloads() != first || !strings.Contains(stderr, "reusing") {
			t.Fatalf("err = %v, downloads %d -> %d, stderr:\n%s", err, first, e.downloads(), stderr)
		}
		if !strings.Contains(stdout, filepath.Join(e.installDir(prefix), "bin")) {
			t.Errorf("a reuse must still say where it is: %q", stdout)
		}
	})
	t.Run("with a pin that matches what was installed", func(t *testing.T) {
		e, r, prefix := setup(t)
		first := e.downloads()
		if _, stderr, err := e.set("HARNESS_SHA256SUMS="+r.sums).run("--prefix", prefix, instVersion); err != nil || e.downloads() != first {
			t.Fatalf("err = %v, downloads %d -> %d\n%s", err, first, e.downloads(), stderr)
		}
	})
	t.Run("with a pin that does not: the install is replaced or refused", func(t *testing.T) {
		e, _, prefix := setup(t)
		first := e.downloads()
		_, stderr, err := e.set("HARNESS_SHA256SUMS="+digest([]byte("another release"))).run("--prefix", prefix, instVersion)
		if err == nil || e.downloads() == first || !strings.Contains(stderr, "does not match HARNESS_SHA256SUMS") {
			t.Fatalf("err = %v, downloads %d -> %d, want a refusal after fetching the checksum file:\n%s", err, first, e.downloads(), stderr)
		}
		if got := e.harness(prefix, "version"); got != instVersion {
			t.Errorf("the refusal destroyed the install: %q", got)
		}
	})
	t.Run("an install made without the pin is replaced by one that matches it", func(t *testing.T) {
		e, r, prefix := setup(t)
		write(t, filepath.Join(e.installDir(prefix), ".checksums.txt"), "tampered\n")
		first := e.downloads()
		if _, stderr, err := e.set("HARNESS_SHA256SUMS="+r.sums).run("--prefix", prefix, instVersion); err != nil || e.downloads() == first {
			t.Fatalf("err = %v, downloads %d -> %d, want a fresh install\n%s", err, first, e.downloads(), stderr)
		}
		if b, _ := os.ReadFile(filepath.Join(e.installDir(prefix), ".checksums.txt")); !strings.Contains(string(b), "install.sh") {
			t.Errorf("the checksum file of the install was not replaced: %q", b)
		}
	})
	t.Run("a broken install is replaced", func(t *testing.T) {
		e, _, prefix := setup(t)
		write(t, filepath.Join(e.installDir(prefix), "bin", "harness"), "#!/bin/sh\necho v0.0.1\n")
		if err := os.Chmod(filepath.Join(e.installDir(prefix), "bin", "harness"), 0o755); err != nil {
			t.Fatal(err)
		}
		first := e.downloads()
		if _, stderr, err := e.run("--prefix", prefix, instVersion); err != nil || e.downloads() == first {
			t.Fatalf("err = %v, downloads %d -> %d\n%s", err, first, e.downloads(), stderr)
		}
		if got := e.harness(prefix, "version"); got != instVersion {
			t.Errorf("version = %q after the replacement", got)
		}
		if entries, _ := os.ReadDir(filepath.Join(e.installDir(prefix))); len(entries) == 0 {
			t.Error("the install is empty")
		}
		if _, err := os.Stat(filepath.Join(e.installDir(prefix), "harness_v1.2.3_linux_amd64")); err == nil {
			t.Error("the new install was moved inside the old one")
		}
	})
}

func TestInstallTellsTheJob(t *testing.T) {
	e := newInstallEnv(t)
	publishRelease(t, e.srv, "dl.test", instVersion, pinnedCLI)
	prefix := t.TempDir()
	githubPath, githubEnv := filepath.Join(t.TempDir(), "path"), filepath.Join(t.TempDir(), "env")
	write(t, githubPath, "/already/there\n")
	write(t, githubEnv, "KEEP=1\n")
	stdout, stderr, err := e.set("GITHUB_PATH="+githubPath, "GITHUB_ENV="+githubEnv).run("--prefix", prefix, instVersion)
	if err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if stdout != "" {
		t.Errorf("a job needs no profile lines, got %q", stdout)
	}
	dir := e.installDir(prefix)
	if b, _ := os.ReadFile(githubPath); string(b) != "/already/there\n"+dir+"/bin\n" {
		t.Errorf("GITHUB_PATH = %q", b)
	}
	if b, _ := os.ReadFile(githubEnv); string(b) != "KEEP=1\nHARNESS_HOME="+dir+"/harness\n" {
		t.Errorf("GITHUB_ENV = %q", b)
	}
}

func TestInstallPrintsTheProfileLinesOutsideAJob(t *testing.T) {
	e := newInstallEnv(t)
	publishRelease(t, e.srv, "dl.test", instVersion, pinnedCLI)
	prefix := t.TempDir()
	stdout, stderr, err := e.run("--prefix", prefix, instVersion)
	if err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	dir := e.installDir(prefix)
	want := fmt.Sprintf("export PATH=\"%s/bin:$PATH\"\nexport HARNESS_HOME=\"%s/harness\"\n", dir, dir)
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if !strings.Contains(stderr, "installed") {
		t.Errorf("the log goes to stderr: %q", stderr)
	}
}

func TestInstallChoosesThePrefix(t *testing.T) {
	cases := []struct {
		name string
		env  func(t *testing.T, e *installEnv) (extra []string, prefix string)
		args []string
	}{
		{"--prefix", func(t *testing.T, e *installEnv) ([]string, string) { return nil, t.TempDir() }, nil},
		{"RUNNER_TOOL_CACHE", func(t *testing.T, e *installEnv) ([]string, string) {
			p := t.TempDir()
			return []string{"RUNNER_TOOL_CACHE=" + p, "XDG_DATA_HOME=" + t.TempDir()}, p
		}, nil},
		{"XDG_DATA_HOME", func(t *testing.T, e *installEnv) ([]string, string) {
			p := t.TempDir()
			return []string{"XDG_DATA_HOME=" + p}, p
		}, nil},
		{"HOME", func(t *testing.T, e *installEnv) ([]string, string) {
			return nil, filepath.Join(e.home, ".local", "share")
		}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newInstallEnv(t)
			publishRelease(t, e.srv, "dl.test", instVersion, pinnedCLI)
			extra, prefix := c.env(t, e)
			args := []string{instVersion}
			if c.name == "--prefix" {
				args = append([]string{"--prefix", prefix}, args...)
			}
			if _, stderr, err := e.set(extra...).run(args...); err != nil {
				t.Fatalf("err = %v\n%s", err, stderr)
			}
			if got := e.harness(prefix, "version"); got != instVersion {
				t.Errorf("version = %q", got)
			}
		})
	}
}

func TestInstallUsesThePublicReleaseURLByDefault(t *testing.T) {
	e := newInstallEnv(t)
	host := "git.cbx95.kitesize.fr"
	publishRelease(t, e.srv, host, instVersion, pinnedCLI)
	// The default is the repository's release downloads: the files sit under .../releases/download/.
	if err := os.MkdirAll(filepath.Join(e.srv, host, "homelab", "ai-harness", "releases"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(e.srv, host, "releases"), filepath.Join(e.srv, host, "homelab", "ai-harness", "releases", "download")); err != nil {
		t.Fatal(err)
	}
	prefix := t.TempDir()
	// An empty HARNESS_DOWNLOAD_URL is the default, as an unset Actions variable is.
	if _, stderr, err := e.set("HARNESS_DOWNLOAD_URL=").run("--prefix", prefix, instVersion); err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if want := "https://git.cbx95.kitesize.fr/homelab/ai-harness/releases/download/v1.2.3/harness_v1.2.3_checksums.txt"; !strings.Contains(e.calls(), want) {
		t.Errorf("curl calls miss %s:\n%s", want, e.calls())
	}
}

// configs is what curl was given with -K, per URL, in the order of the calls.
func (e *installEnv) configs() string {
	b, _ := os.ReadFile(filepath.Join(e.fake, "configs"))
	return string(b)
}

// configOf is the -K config sent with the request for a URL, empty for none.
func (e *installEnv) configOf(urlPart string) string {
	var got []string
	for _, line := range strings.Split(e.configs(), "\n") {
		if url, cfg, _ := strings.Cut(line, "\t"); strings.Contains(url, urlPart) {
			got = append(got, cfg)
		}
	}
	return strings.Join(got, "\n")
}

func TestInstallSendsTheDownloadTokenToTheReleaseHostOnly(t *testing.T) {
	needTools(t, "bash")
	const secret = "s3cr3t-T0KEN.value"
	const header = `header = "Authorization: token ` + secret + `"`
	newRelease := func(t *testing.T) *installEnv {
		e := newInstallEnv(t)
		publishRelease(t, e.srv, "dl.test", instVersion, "2.5.6")
		fakeClaudeInstaller(t, e, claudeInstallerBody+"echo \"${HARNESS_DOWNLOAD_TOKEN:-unset}\" > \"$FAKE/installer-token\"\n")
		return e
	}
	run := func(e *installEnv, args ...string) (stdout, stderr string, err error) {
		return e.set("HARNESS_CLAUDE_INSTALLER_URL=http://claude.test/install.sh").run(append(args, "--prefix", t.TempDir(), instVersion)...)
	}
	// noLeak checks the secret is nowhere a log, a process list or the next step could read it.
	noLeak := func(t *testing.T, e *installEnv, stdout, stderr string) {
		t.Helper()
		for name, text := range map[string]string{"stdout": stdout, "stderr": stderr, "the curl arguments": e.calls()} {
			if strings.Contains(text, secret) {
				t.Errorf("the token is in %s:\n%s", name, text)
			}
		}
	}

	t.Run("goes to the checksum file and the archive", func(t *testing.T) {
		e := newRelease(t)
		stdout, stderr, err := e.set("HARNESS_DOWNLOAD_TOKEN="+secret).run("--prefix", t.TempDir(), instVersion)
		if err != nil {
			t.Fatalf("err = %v\n%s", err, stderr)
		}
		for _, file := range []string{"harness_v1.2.3_checksums.txt", "harness_v1.2.3_linux_amd64.tar.gz"} {
			if got := e.configOf(file); got != header {
				t.Errorf("the request for %s was given the config %q, want %q", file, got, header)
			}
		}
		noLeak(t, e, stdout, stderr)
	})
	t.Run("is not sent when it is not set", func(t *testing.T) {
		e := newRelease(t)
		if _, stderr, err := run(e, "--claude"); err != nil {
			t.Fatalf("err = %v\n%s", err, stderr)
		}
		for _, line := range strings.Split(strings.TrimSpace(e.configs()), "\n") {
			if _, cfg, _ := strings.Cut(line, "\t"); cfg != "" {
				t.Errorf("a request was given a config with no token set: %q", line)
			}
		}
		if !strings.Contains(e.configs(), "harness_v1.2.3_checksums.txt") {
			t.Fatalf("the release was not downloaded:\n%s", e.configs())
		}
	})
	t.Run("an empty token is no token", func(t *testing.T) {
		e := newRelease(t)
		if _, stderr, err := e.set("HARNESS_DOWNLOAD_TOKEN=").run("--prefix", t.TempDir(), instVersion); err != nil {
			t.Fatalf("err = %v\n%s", err, stderr)
		}
		if strings.Contains(e.configs(), "Authorization") {
			t.Errorf("an empty token sent a header:\n%s", e.configs())
		}
	})
	t.Run("does not go to the Claude installer, nor into its environment", func(t *testing.T) {
		e := newRelease(t)
		stdout, stderr, err := e.set("HARNESS_DOWNLOAD_TOKEN="+secret, "HARNESS_CLAUDE_INSTALLER_URL=http://claude.test/install.sh").run("--claude", "--prefix", t.TempDir(), instVersion)
		if err != nil {
			t.Fatalf("err = %v\n%s", err, stderr)
		}
		if got := e.configOf("claude.test"); got != "" {
			t.Errorf("the Claude installer was downloaded with the config %q", got)
		}
		if b, _ := os.ReadFile(filepath.Join(e.fake, "installer-token")); strings.TrimSpace(string(b)) != "unset" {
			t.Errorf("the Claude installer's environment has the token: %q", b)
		}
		noLeak(t, e, stdout, stderr)
	})
	t.Run("is not in the error of a failed download", func(t *testing.T) {
		e := newRelease(t)
		if err := os.Remove(filepath.Join(e.srv, "dl.test", "releases", instVersion, "harness_v1.2.3_linux_amd64.tar.gz")); err != nil {
			t.Fatal(err)
		}
		stdout, stderr, err := e.set("HARNESS_DOWNLOAD_TOKEN="+secret).run("--prefix", t.TempDir(), instVersion)
		if err == nil || !strings.Contains(stderr, "download http://dl.test/releases/v1.2.3/harness_v1.2.3_linux_amd64.tar.gz failed") {
			t.Fatalf("err = %v, want the download named in:\n%s", err, stderr)
		}
		noLeak(t, e, stdout, stderr)
	})
	t.Run("is refused when it could not be a header value, without printing it", func(t *testing.T) {
		for name, bad := range map[string]string{"a quote": `abc"def`, "a newline": "abc\ndef", "a space": "abc def", "a backslash": `abc\def`} {
			t.Run(name, func(t *testing.T) {
				e := newRelease(t)
				stdout, stderr, err := e.set("HARNESS_DOWNLOAD_TOKEN="+bad).run("--prefix", t.TempDir(), instVersion)
				if err == nil || !strings.Contains(stderr, "HARNESS_DOWNLOAD_TOKEN has a character") {
					t.Fatalf("err = %v, want the token refused:\n%s", err, stderr)
				}
				if e.downloads() != 0 {
					t.Errorf("a download started with a refused token:\n%s", e.calls())
				}
				if strings.Contains(stdout+stderr, "def") {
					t.Errorf("the token is printed:\n%s%s", stdout, stderr)
				}
			})
		}
	})
}

func TestInstallAMirrorWithATrailingSlash(t *testing.T) {
	e := newInstallEnv(t)
	publishRelease(t, e.srv, "dl.test", instVersion, pinnedCLI)
	if _, stderr, err := e.set("HARNESS_DOWNLOAD_URL="+instBase+"/").run("--prefix", t.TempDir(), instVersion); err != nil {
		t.Fatalf("err = %v\n%s", err, stderr)
	}
	if strings.Contains(e.calls(), "releases//") {
		t.Errorf("a double slash in the URL:\n%s", e.calls())
	}
}

// fakeClaudeInstaller serves an installer that puts a claude at the version it is given in
// $HOME/.local/bin, as the official one does, and records its arguments.
func fakeClaudeInstaller(t *testing.T, e *installEnv, body string) {
	t.Helper()
	write(t, filepath.Join(e.srv, "claude.test", "install.sh"), body)
}

const claudeInstallerBody = `echo "$@" >> "$FAKE/installer-args"
mkdir -p "$HOME/.local/bin"
printf '#!/bin/sh\necho "%s (Claude Code)"\n' "$1" > "$HOME/.local/bin/claude"
chmod +x "$HOME/.local/bin/claude"
`

func writeClaude(t *testing.T, e *installEnv, version string) {
	t.Helper()
	p := filepath.Join(e.home, ".local", "bin", "claude")
	write(t, p, fmt.Sprintf("#!/bin/sh\necho \"%s (Claude Code)\"\n", version))
	if err := os.Chmod(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestInstallClaude(t *testing.T) {
	needTools(t, "bash")
	run := func(t *testing.T, e *installEnv, prefix string) (githubPath, githubEnv, stderr string, err error) {
		githubPath, githubEnv = filepath.Join(t.TempDir(), "path"), filepath.Join(t.TempDir(), "env")
		_, stderr, err = e.set("GITHUB_PATH="+githubPath, "GITHUB_ENV="+githubEnv, "HARNESS_CLAUDE_INSTALLER_URL=http://claude.test/install.sh").
			run("--claude", "--prefix", prefix, instVersion)
		return
	}
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }

	t.Run("installs the version the release pins", func(t *testing.T) {
		e := newInstallEnv(t)
		publishRelease(t, e.srv, "dl.test", instVersion, "2.5.6")
		fakeClaudeInstaller(t, e, claudeInstallerBody)
		githubPath, githubEnv, stderr, err := run(t, e, t.TempDir())
		if err != nil {
			t.Fatalf("err = %v\n%s", err, stderr)
		}
		if got := strings.TrimSpace(read(filepath.Join(e.fake, "installer-args"))); got != "2.5.6" {
			t.Errorf("the installer was given %q, want the pinned 2.5.6", got)
		}
		if !strings.Contains(read(githubPath), e.home+"/.local/bin\n") {
			t.Errorf("GITHUB_PATH = %q, want $HOME/.local/bin", read(githubPath))
		}
		for _, want := range []string{"DISABLE_AUTOUPDATER=1\n", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1\n", "HARNESS_HOME="} {
			if !strings.Contains(read(githubEnv), want) {
				t.Errorf("GITHUB_ENV = %q, want %q", read(githubEnv), want)
			}
		}
	})
	t.Run("is skipped when the pinned version is there", func(t *testing.T) {
		e := newInstallEnv(t)
		publishRelease(t, e.srv, "dl.test", instVersion, "2.5.6")
		fakeClaudeInstaller(t, e, claudeInstallerBody)
		writeClaude(t, e, "2.5.6")
		githubPath, githubEnv, stderr, err := run(t, e, t.TempDir())
		if err != nil {
			t.Fatalf("err = %v\n%s", err, stderr)
		}
		if _, err := os.Stat(filepath.Join(e.fake, "installer-args")); err == nil || strings.Contains(e.calls(), "claude.test") {
			t.Errorf("the installer was fetched or run:\n%s", e.calls())
		}
		if !strings.Contains(read(githubEnv), "DISABLE_AUTOUPDATER=1\n") || !strings.Contains(read(githubPath), ".local/bin") {
			t.Errorf("the environment is still set up: %q %q", read(githubPath), read(githubEnv))
		}
	})
	t.Run("replaces another version", func(t *testing.T) {
		e := newInstallEnv(t)
		publishRelease(t, e.srv, "dl.test", instVersion, "2.5.6")
		fakeClaudeInstaller(t, e, claudeInstallerBody)
		writeClaude(t, e, "2.0.0")
		if _, _, stderr, err := run(t, e, t.TempDir()); err != nil {
			t.Fatalf("err = %v\n%s", err, stderr)
		}
		if got := strings.TrimSpace(read(filepath.Join(e.fake, "installer-args"))); got != "2.5.6" {
			t.Errorf("the installer was given %q", got)
		}
	})
	t.Run("prints the profile lines outside a job", func(t *testing.T) {
		e := newInstallEnv(t)
		publishRelease(t, e.srv, "dl.test", instVersion, "2.5.6")
		fakeClaudeInstaller(t, e, claudeInstallerBody)
		stdout, stderr, err := e.set("HARNESS_CLAUDE_INSTALLER_URL=http://claude.test/install.sh").run("--claude", "--prefix", t.TempDir(), instVersion)
		if err != nil {
			t.Fatalf("err = %v\n%s", err, stderr)
		}
		for _, want := range []string{`export PATH="` + e.home + `/.local/bin:$PATH"`, `export DISABLE_AUTOUPDATER="1"`, `export CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC="1"`} {
			if !strings.Contains(stdout, want) {
				t.Errorf("stdout misses %q:\n%s", want, stdout)
			}
		}
	})
	t.Run("fails when the installer does", func(t *testing.T) {
		e := newInstallEnv(t)
		publishRelease(t, e.srv, "dl.test", instVersion, "2.5.6")
		fakeClaudeInstaller(t, e, "echo boom >&2\nexit 1\n")
		_, _, stderr, err := run(t, e, t.TempDir())
		if err == nil || !strings.Contains(stderr, "the Claude Code installer http://claude.test/install.sh failed for 2.5.6") {
			t.Fatalf("err = %v, want the installer named in:\n%s", err, stderr)
		}
		if n := strings.Count(read(filepath.Join(e.fake, "calls")), "claude.test"); n != 1 {
			t.Errorf("the installer script was downloaded %d times, want once and run three times", n)
		}
	})
	t.Run("fails when the installer cannot be downloaded", func(t *testing.T) {
		e := newInstallEnv(t)
		publishRelease(t, e.srv, "dl.test", instVersion, "2.5.6")
		_, _, stderr, err := run(t, e, t.TempDir())
		if err == nil || !strings.Contains(stderr, "download http://claude.test/install.sh failed") {
			t.Fatalf("err = %v, want the download named in:\n%s", err, stderr)
		}
	})
	t.Run("fails when claude is not the version afterwards", func(t *testing.T) {
		e := newInstallEnv(t)
		publishRelease(t, e.srv, "dl.test", instVersion, "2.5.6")
		fakeClaudeInstaller(t, e, "exit 0\n")
		_, _, stderr, err := run(t, e, t.TempDir())
		if err == nil || !strings.Contains(stderr, "claude does not report 2.5.6") {
			t.Fatalf("err = %v, want the check named in:\n%s", err, stderr)
		}
	})
	t.Run("the release does not pin a version", func(t *testing.T) {
		e := newInstallEnv(t)
		publishRelease(t, e.srv, "dl.test", instVersion, "")
		fakeClaudeInstaller(t, e, claudeInstallerBody)
		_, _, stderr, err := run(t, e, t.TempDir())
		if err == nil || !strings.Contains(stderr, "does not pin a Claude Code version") {
			t.Fatalf("err = %v, want the missing pin named in:\n%s", err, stderr)
		}
	})
}
