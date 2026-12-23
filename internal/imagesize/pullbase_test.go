package imagesize

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeRegistryDocker stands in for docker for .gitea/scripts/pull-base.sh. Its directory holds the
// daemon and the registry:
//   - ref.<ref>: a local reference and the image ID it points to (/ : @ in <ref> become _);
//   - manifest.<ref>: what `manifest inspect <ref>` prints;
//   - anon-ok: the registry serves anonymous users; else a pull or a manifest needs the
//     DOCKER_CONFIG's config.json to hold "auths", which login writes when its standard input is
//     the content of token;
//   - id.<digest>: the image ID a pull of that digest gives (X by default);
//   - pull-fail: every pull fails; tag-fail-once: the first tag fails after removing its source,
//     as another run's cleanup would.
//   - containerd-store: it behaves as Docker's containerd image store, which the build runners use:
//     `rmi` of a digest reference (<repo>@<digest>) also removes every reference to the same image,
//     its tags included. Without it, `rmi` removes the named reference only.
//
// `image inspect --format '{{len .RepoTags}}'` prints the number of tags on the image.
//
// Each call is appended to calls, one line: CALL <args> | CONFIG <DOCKER_CONFIG> | JSON <its
// config.json> | STDIN <login's standard input>.
const fakeRegistryDocker = `#!/bin/sh
dir=$(dirname "$0")
cfg=${DOCKER_CONFIG:-none}
json=$(tr -d '\n' < "$cfg/config.json" 2>/dev/null)
enc() { printf '%s' "$1" | tr '/:@' '___'; }
authed() { [ -e "$dir/anon-ok" ] || grep -q '"auths"' "$cfg/config.json" 2>/dev/null; }
for last; do :; done
stdin=""
[ "$1" = login ] && stdin=$(cat)
printf 'CALL %s | CONFIG %s | JSON %s | STDIN %s\n' "$*" "$cfg" "$json" "$stdin" >> "$dir/calls"
case "$1" in
  login)
    [ -e "$dir/token" ] && [ "$stdin" = "$(cat "$dir/token")" ] || { echo "fake docker: login refused" >&2; exit 1; }
    printf '{"auths":{"reg":{"auth":"x"}}}\n' > "$cfg/config.json" ;;
  logout) printf '{}\n' > "$cfg/config.json" ;;
  manifest)
    authed || { echo "fake docker: unauthorized" >&2; exit 1; }
    cat "$dir/manifest.$(enc "$last")" 2>/dev/null || { echo "fake docker: manifest unknown" >&2; exit 1; } ;;
  pull)
    authed || { echo "fake docker: unauthorized" >&2; exit 1; }
    [ -e "$dir/pull-fail" ] && { echo "fake docker: pull failed" >&2; exit 1; }
    d=${last#*@}
    id=$(cat "$dir/id.$(enc "$d")" 2>/dev/null || echo X)
    printf '%s\n' "$id" > "$dir/ref.$(enc "$last")" ;;
  tag)
    if [ -e "$dir/tag-fail-once" ]; then rm -f "$dir/tag-fail-once" "$dir/ref.$(enc "$2")"; echo "fake docker: no such image" >&2; exit 1; fi
    cp "$dir/ref.$(enc "$2")" "$dir/ref.$(enc "$3")" 2>/dev/null || { echo "fake docker: no such image" >&2; exit 1; } ;;
  rmi)
    shift
    for r; do
      f="$dir/ref.$(enc "$r")"
      [ -e "$f" ] || { echo "fake docker: no such image $r" >&2; exit 1; }
      case "$r" in
        *@*)
          [ -e "$dir/containerd-store" ] || { rm "$f"; continue; }
          # The containerd image store: a digest reference goes with every tag on its digest.
          id=$(cat "$f")
          for o in "$dir"/ref.*; do [ "$(cat "$o")" = "$id" ] && rm "$o"; done ;;
        *) rm "$f" ;;
      esac
    done ;;
  image)
    f="$dir/ref.$(enc "$last")"
    [ -e "$f" ] || exit 1
    if [ "$3" = --format ]; then
      # {{len .RepoTags}}: the tags (not digest references) on the same image.
      id=$(cat "$f"); n=0
      for o in "$dir"/ref.*; do
        case "$o" in *_sha256_*) continue ;; esac
        [ "$(cat "$o")" = "$id" ] && n=$((n + 1))
      done
      echo "$n"
    fi ;;
  *) echo "fake docker: unexpected $*" >&2; exit 2 ;;
esac
`

const (
	regImage = "reg.example/ai-bot/harness-runner"
	local    = regImage + ":run-7"
	digestA  = "sha256:aaaa"
	digestB  = "sha256:bbbb"
	token    = "s3cr3t-read-token"
)

// index is a pretty-printed index of :main as `docker manifest inspect` prints it: amd64 is
// digestA, arm64 digestB, and an attestation manifest.
const index = `{
   "schemaVersion": 2,
   "mediaType": "application/vnd.oci.image.index.v1+json",
   "manifests": [
      {
         "mediaType": "application/vnd.oci.image.manifest.v1+json",
         "digest": "sha256:aaaa",
         "size": 1,
         "platform": {
            "architecture": "amd64",
            "os": "linux"
         }
      },
      {
         "mediaType": "application/vnd.oci.image.manifest.v1+json",
         "digest": "sha256:bbbb",
         "size": 1,
         "platform": {
            "architecture": "arm64",
            "os": "linux",
            "variant": "v8"
         }
      },
      {
         "mediaType": "application/vnd.oci.image.manifest.v1+json",
         "digest": "sha256:cccc",
         "size": 1,
         "platform": {
            "architecture": "unknown",
            "os": "unknown"
         }
      }
   ]
}
`

var encRef = strings.NewReplacer("/", "_", ":", "_", "@", "_")

// pullScript is the path of the protected script. Its tests skip while the branch has neither the
// script nor an image.yaml that runs it (it reaches a branch only with /ai apply-ci, D13), and fail
// when image.yaml runs it and it is missing.
func pullScript(t *testing.T) string {
	t.Helper()
	script := filepath.Join("..", "..", ".gitea", "scripts", "pull-base.sh")
	if _, err := os.Stat(script); err == nil {
		return script
	}
	wf, err := os.ReadFile(filepath.Join("..", "..", ".gitea", "workflows", "image.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(wf), ".gitea/scripts/pull-base.sh") {
		t.Fatal("image.yaml runs .gitea/scripts/pull-base.sh, which is missing")
	}
	t.Skip(".gitea/scripts/pull-base.sh is not on this branch yet: apply the CI handoff of #508")
	return ""
}

type registry struct {
	dir string
	t   *testing.T
}

func newRegistry(t *testing.T) *registry {
	t.Helper()
	r := &registry{dir: t.TempDir(), t: t}
	r.write("docker", fakeRegistryDocker, 0o755)
	r.write("manifest."+encRef.Replace(regImage+":main"), index, 0o644)
	r.write("manifest."+encRef.Replace(regImage+":main-go"), index, 0o644)
	return r
}

func (r *registry) write(name, content string, mode os.FileMode) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(content), mode); err != nil {
		r.t.Fatal(err)
	}
}

func (r *registry) setRef(ref, id string) { r.write("ref."+encRef.Replace(ref), id+"\n", 0o644) }

// ref is the image ID a local reference points to, "" when there is none.
func (r *registry) ref(ref string) string {
	b, err := os.ReadFile(filepath.Join(r.dir, "ref."+encRef.Replace(ref)))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (r *registry) calls() []string {
	b, err := os.ReadFile(filepath.Join(r.dir, "calls"))
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func (r *registry) callsOf(verb string) []string {
	var out []string
	for _, c := range r.calls() {
		if strings.HasPrefix(c, "CALL "+verb+" ") {
			out = append(out, c)
		}
	}
	return out
}

func (r *registry) bases() string {
	b, err := os.ReadFile(filepath.Join(r.dir, "size-bases"))
	if err != nil {
		return ""
	}
	return string(b)
}

// run executes pull-base.sh with the event, base branch and token, and the runner's own docker login
// (PACKAGES_TOKEN, as the push step leaves it) in the ambient DOCKER_CONFIG.
func (r *registry) run(event, baseRef, tok string, args ...string) (string, error) {
	r.t.Helper()
	script := pullScript(r.t)
	home := filepath.Join(r.dir, "home-docker")
	if err := os.MkdirAll(home, 0o755); err != nil {
		r.t.Fatal(err)
	}
	r.write(filepath.Join("home-docker", "config.json"), `{"auths":{"reg.example":{"auth":"write-token"}}}`, 0o600)
	cmd := exec.Command("sh", append([]string{script}, args...)...)
	cmd.Env = append(os.Environ(),
		"PATH="+r.dir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"DOCKER_CONFIG="+home,
		"IMAGE="+regImage, "LOCAL="+local, "ARCH=amd64", "REGISTRY_USER=ai-bot",
		"SIZE_BASES="+filepath.Join(r.dir, "size-bases"),
		"GITHUB_EVENT_NAME="+event, "GITHUB_BASE_REF="+baseRef, "PACKAGES_READ_TOKEN="+tok)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// assertNoTempConfigs checks that no temporary DOCKER_CONFIG the script created is left.
func (r *registry) assertNoTempConfigs() {
	r.t.Helper()
	left, err := filepath.Glob(filepath.Join(r.dir, "size-bases.docker.*"))
	if err != nil {
		r.t.Fatal(err)
	}
	if len(left) > 0 {
		r.t.Errorf("temporary DOCKER_CONFIG directories left: %v", left)
	}
	for _, c := range r.calls() {
		if i := strings.Index(c, "CONFIG "); i >= 0 {
			d := strings.Fields(c[i+len("CONFIG "):])[0]
			if strings.Contains(d, "size-bases.docker.") {
				if _, err := os.Stat(d); err == nil {
					r.t.Errorf("the DOCKER_CONFIG %s is left", d)
				}
			}
		}
	}
}

// assertSafeRemovals checks that nothing was removed with -f, by image ID, or pruned.
func (r *registry) assertSafeRemovals() {
	r.t.Helper()
	for _, c := range r.calls() {
		if strings.Contains(c, "prune") {
			r.t.Errorf("a prune: %s", c)
		}
	}
	for _, c := range r.callsOf("rmi") {
		args := strings.Fields(strings.SplitN(strings.TrimPrefix(c, "CALL rmi "), " | ", 2)[0])
		for _, a := range args {
			if strings.HasPrefix(a, "-") || !strings.HasPrefix(a, regImage) {
				r.t.Errorf("rmi of %q, not by name: %s", a, c)
			}
		}
	}
}

func TestPullBaseGate(t *testing.T) {
	tests := []struct{ name, event, baseRef, want string }{
		{"AC-13 a push to main pulls nothing", "push", "", "this is a 'push' event"},
		{"AC-14 a pull request to another branch pulls nothing", "pull_request", "feature/x", "this one's base branch is 'feature/x'"},
		{"a manual run pulls nothing", "workflow_dispatch", "", "this is a 'workflow_dispatch' event"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newRegistry(t)
			r.write("anon-ok", "", 0o644)
			out, err := r.run(tc.event, tc.baseRef, token, "base=main", "go=main-go")
			if err != nil {
				t.Fatalf("err = %v:\n%s", err, out)
			}
			if c := r.calls(); len(c) > 0 {
				t.Errorf("docker was called: %v", c)
			}
			for _, target := range []string{"base", "go"} {
				if !strings.Contains(r.bases(), target+" skip the growth is checked on pull requests to main only, and "+tc.want) {
					t.Errorf("no skip line for %s:\n%s", target, r.bases())
				}
			}
		})
	}
}

func TestPullBaseAnonymous(t *testing.T) {
	// AC-6: the registry serves anonymous users: no login, and the DOCKER_CONFIG of the pull is
	// empty, not the runner's.
	r := newRegistry(t)
	r.write("anon-ok", "", 0o644)
	out, err := r.run("pull_request", "main", token, "base=main", "go=main-go")
	if err != nil {
		t.Fatalf("err = %v:\n%s", err, out)
	}
	if l := r.callsOf("login"); len(l) > 0 {
		t.Errorf("docker login was run: %v", l)
	}
	for _, verb := range []string{"manifest", "pull"} {
		cs := r.callsOf(verb)
		if len(cs) == 0 {
			t.Fatalf("no %s call: %v", verb, r.calls())
		}
		for _, c := range cs {
			if !strings.Contains(c, "| JSON {} |") || strings.Contains(c, "home-docker") {
				t.Errorf("%s did not use an empty DOCKER_CONFIG: %s", verb, c)
			}
		}
	}
	want := "base ok " + local + "-main " + regImage + ":main@" + digestA + "\n" +
		"go ok " + local + "-main-go " + regImage + ":main-go@" + digestA + "\n"
	if got := r.bases(); got != want {
		t.Errorf("SIZE_BASES =\n%s\nwant\n%s", got, want)
	}
	if r.ref(local+"-main") != "X" || r.ref(local+"-main-go") != "X" {
		t.Errorf("the run's base tags are missing:\n%v", r.calls())
	}
	r.assertNoTempConfigs()
	r.assertSafeRemovals()
}

func TestPullBaseContainerdStore(t *testing.T) {
	// On the containerd image store, removing a digest reference removes every tag on its digest
	// (run 18369: the size check found no $LOCAL-main). The run's base tag survives the pull step, and
	// cleanup removes the digest reference the run created only when no tag points to it any more:
	// never the runner's :main or another run's base tag (NFR-3, EC-13).
	tests := []struct {
		name       string
		setup      func(r *registry)
		wantKept   []string // tags that must still point to X after cleanup
		wantDigest string   // what the digest reference points to after cleanup
	}{
		{name: "no other tag: the digest reference goes", wantDigest: ""},
		{
			name:       "the runner's :main shares the digest",
			setup:      func(r *registry) { r.setRef(regImage+":main", "X") },
			wantKept:   []string{regImage + ":main"},
			wantDigest: "X",
		},
		{
			name:       "another run's base tag shares the digest",
			setup:      func(r *registry) { r.setRef(regImage+":run-8-main", "X") },
			wantKept:   []string{regImage + ":run-8-main"},
			wantDigest: "X",
		},
	}
	// The engine checks a run with the branch's copy of the script, and the fixed one reaches the
	// branch only with /ai apply-ci (D13): this test skips while the branch holds the script of
	// before the fix, which it fails (run 18369).
	if b, err := os.ReadFile(pullScript(t)); err == nil && !strings.Contains(string(b), "$SIZE_BASES.created") {
		t.Skip(".gitea/scripts/pull-base.sh on this branch predates the fix for the containerd image store: apply the CI handoff of #508")
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newRegistry(t)
			r.write("anon-ok", "", 0o644)
			r.write("containerd-store", "", 0o644)
			if tc.setup != nil {
				tc.setup(r)
			}
			if out, err := r.run("pull_request", "main", "", "base=main"); err != nil {
				t.Fatalf("err = %v:\n%s", err, out)
			}
			if got := r.ref(local + "-main"); got != "X" {
				t.Fatalf("after the pull step, %s-main points to %q, want X: the size check could not measure it\n%v", local, got, r.calls())
			}
			if r.ref(regImage+"@"+digestA) != "X" {
				t.Fatal("the pull step removed the digest reference before the size check")
			}
			for _, c := range r.callsOf("rmi") {
				t.Errorf("the pull step removed a reference: %s", c)
			}
			out, err := r.run("pull_request", "main", "", "cleanup", "base=main")
			if err != nil {
				t.Fatalf("cleanup: err = %v:\n%s", err, out)
			}
			if r.ref(local+"-main") != "" {
				t.Error("cleanup left the run's base tag")
			}
			for _, k := range tc.wantKept {
				if got := r.ref(k); got != "X" {
					t.Errorf("after cleanup, %s points to %q, want X", k, got)
				}
			}
			if got := r.ref(regImage + "@" + digestA); got != tc.wantDigest {
				t.Errorf("after cleanup, the digest reference points to %q, want %q", got, tc.wantDigest)
			}
			if _, err := os.Stat(filepath.Join(r.dir, "size-bases.created")); !os.IsNotExist(err) {
				t.Errorf("cleanup left size-bases.created (stat: %v)", err)
			}
			r.assertNoTempConfigs()
			r.assertSafeRemovals()
		})
	}
}

func TestPullBaseArchitecture(t *testing.T) {
	// The digest pulled is the one of ARCH; an index without ARCH is a skip (AC-11).
	r := newRegistry(t)
	r.write("anon-ok", "", 0o644)
	r.write("manifest."+encRef.Replace(regImage+":main-go"), strings.Replace(index, `"amd64"`, `"riscv64"`, 1), 0o644)
	out, err := r.run("pull_request", "main", "", "base=main", "go=main-go")
	if err != nil {
		t.Fatalf("err = %v:\n%s", err, out)
	}
	for _, c := range r.callsOf("pull") {
		if !strings.Contains(c, "@"+digestA) {
			t.Errorf("pulled another architecture: %s", c)
		}
	}
	if !strings.Contains(r.bases(), "go skip no base image for amd64 in "+regImage+":main-go") {
		t.Errorf("no skip line for go:\n%s", r.bases())
	}
}

func TestPullBaseToken(t *testing.T) {
	tests := []struct {
		name     string
		setup    func(r *registry)
		tok      string
		wantBase string
		wantOut  string
	}{
		{
			name:     "AC-7 anonymous refused, token accepted",
			setup:    func(r *registry) { r.write("token", token, 0o600) },
			tok:      token,
			wantBase: "base ok " + local + "-main " + regImage + ":main@" + digestA,
		},
		{
			name:     "AC-9 anonymous refused, no token",
			setup:    func(r *registry) { r.write("token", token, 0o600) },
			wantBase: "base skip the anonymous pull of " + regImage + ":main failed and PACKAGES_READ_TOKEN is not set",
		},
		{
			name:     "AC-10 anonymous refused, token refused",
			setup:    func(r *registry) { r.write("token", "another", 0o600) },
			tok:      token,
			wantBase: "base skip the anonymous pull of " + regImage + ":main failed and the read-only token was refused",
			wantOut:  "the read-only token was refused",
		},
		{
			name: "AC-11 no :main published",
			setup: func(r *registry) {
				r.write("token", token, 0o600)
				_ = os.Remove(filepath.Join(r.dir, "manifest."+encRef.Replace(regImage+":main")))
			},
			tok:      token,
			wantBase: "base skip cannot pull " + regImage + ":main, anonymously or with the read-only token",
		},
		{
			name: "AC-8 the pull fails after the login",
			setup: func(r *registry) {
				r.write("token", token, 0o600)
				r.write("pull-fail", "", 0o644)
			},
			tok:      token,
			wantBase: "base skip cannot pull " + regImage + ":main, anonymously or with the read-only token",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newRegistry(t)
			tc.setup(r)
			out, err := r.run("pull_request", "main", tc.tok, "base=main")
			if err != nil {
				t.Fatalf("err = %v, want exit 0:\n%s", err, out)
			}
			if got := r.bases(); got != tc.wantBase+"\n" {
				t.Errorf("SIZE_BASES =\n%s\nwant\n%s", got, tc.wantBase)
			}
			if !strings.Contains(out, tc.wantOut) {
				t.Errorf("output does not contain %q:\n%s", tc.wantOut, out)
			}
			logins := r.callsOf("login")
			if tc.tok == "" && len(logins) > 0 {
				t.Errorf("a login without a token: %v", logins)
			}
			for _, l := range logins {
				args := strings.SplitN(l, " | ", 2)[0]
				if !strings.Contains(args, "--password-stdin") || !strings.Contains(args, "-u ai-bot") || !strings.Contains(args, "reg.example") {
					t.Errorf("login is not 'login reg.example -u ai-bot --password-stdin': %s", l)
				}
				if !strings.HasSuffix(l, "| STDIN "+tc.tok) {
					t.Errorf("the token is not on login's standard input: %s", l)
				}
			}
			if tc.tok != "" {
				if len(logins) != 1 {
					t.Errorf("logins = %v, want one", logins)
				}
				for _, c := range r.calls() {
					if strings.Contains(strings.SplitN(c, " | STDIN ", 2)[0], tc.tok) {
						t.Errorf("the token is in an argument or a config: %s", c)
					}
				}
				if strings.Contains(out, tc.tok) {
					t.Errorf("the token is printed:\n%s", out)
				}
			}
			r.assertNoTempConfigs()
			r.assertSafeRemovals()
		})
	}
}

func TestPullBaseReferences(t *testing.T) {
	// AC-21: the runner's :main points to X and the digest resolves to X. Afterwards :main is X, the
	// digest reference that existed before stays, and cleanup removes the run's own tags by name.
	r := newRegistry(t)
	r.write("anon-ok", "", 0o644)
	r.setRef(regImage+":main", "X")
	r.setRef(regImage+":main-go", "Y")
	r.setRef(regImage+"@"+digestA, "X")
	r.write("id."+encRef.Replace(digestA), "X", 0o644)
	if out, err := r.run("pull_request", "main", "", "base=main", "go=main-go"); err != nil {
		t.Fatalf("err = %v:\n%s", err, out)
	}
	if got := r.ref(regImage + ":main"); got != "X" {
		t.Errorf(":main points to %q, want X", got)
	}
	if got := r.ref(regImage + ":main-go"); got != "Y" {
		t.Errorf(":main-go points to %q, want Y", got)
	}
	if r.ref(regImage+"@"+digestA) != "X" {
		t.Error("the digest reference that existed before was removed")
	}
	for _, c := range r.callsOf("tag") {
		if strings.Contains(c, " "+regImage+":main ") || strings.Contains(c, " "+regImage+":main-go ") {
			t.Errorf("a :main tag was written: %s", c)
		}
	}
	if r.ref(local+"-main") != "X" || r.ref(local+"-main-go") != "X" {
		t.Fatal("the run's base tags are missing")
	}
	// A leftover DOCKER_CONFIG of a killed run is removed by the cleanup too.
	if err := os.MkdirAll(filepath.Join(r.dir, "size-bases.docker.left"), 0o700); err != nil {
		t.Fatal(err)
	}
	if out, err := r.run("pull_request", "main", "", "cleanup"); err != nil {
		t.Fatalf("cleanup: err = %v:\n%s", err, out)
	}
	if r.ref(local+"-main") != "" || r.ref(local+"-main-go") != "" {
		t.Error("cleanup left the run's base tags")
	}
	if r.ref(regImage+":main") != "X" || r.ref(regImage+"@"+digestA) != "X" {
		t.Error("cleanup removed a reference the run did not create")
	}
	r.assertNoTempConfigs()
	r.assertSafeRemovals()
	// A second cleanup, with nothing left, is fine.
	if out, err := r.run("pull_request", "main", "", "cleanup"); err != nil {
		t.Fatalf("second cleanup: err = %v:\n%s", err, out)
	}
}

func TestPullBaseReleaseConfigs(t *testing.T) {
	// A pull step stopped at its timeout after its login leaves its DOCKER_CONFIG behind; the next
	// step, before any file of the branch runs, logs it out and removes it, and keeps the run's base
	// tags for the size check (NFR-1, EC-11).
	r := newRegistry(t)
	r.write("anon-ok", "", 0o644)
	if out, err := r.run("pull_request", "main", "", "base=main"); err != nil {
		t.Fatalf("err = %v:\n%s", err, out)
	}
	left := filepath.Join(r.dir, "size-bases.docker.left")
	if err := os.MkdirAll(left, 0o700); err != nil {
		t.Fatal(err)
	}
	r.write(filepath.Join("size-bases.docker.left", "config.json"), `{"auths":{"reg.example":{"auth":"read-token"}}}`, 0o600)
	before := len(r.calls())
	out, err := r.run("pull_request", "main", "", "release-configs")
	if err != nil {
		t.Fatalf("release-configs: err = %v:\n%s", err, out)
	}
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Errorf("the leftover DOCKER_CONFIG is still there (stat: %v)", err)
	}
	calls := r.calls()[before:]
	if len(calls) != 1 || !strings.HasPrefix(calls[0], "CALL logout reg.example ") || !strings.Contains(calls[0], "CONFIG "+left+" ") {
		t.Errorf("calls = %v, want one logout of the leftover config", calls)
	}
	if r.ref(local+"-main") != "X" {
		t.Error("release-configs removed the run's base tag")
	}
	if got := r.bases(); !strings.HasPrefix(got, "base ok ") {
		t.Errorf("release-configs changed SIZE_BASES: %q", got)
	}
	r.assertNoTempConfigs()
	r.assertSafeRemovals()
	// With nothing left, it runs no docker command and passes.
	before = len(r.calls())
	if out, err := r.run("pull_request", "main", "", "release-configs"); err != nil {
		t.Fatalf("second release-configs: err = %v:\n%s", err, out)
	}
	if n := len(r.calls()) - before; n != 0 {
		t.Errorf("%d docker calls with nothing to release", n)
	}
	if out, err := r.run("pull_request", "main", "", "release-configs", "base=main"); err == nil {
		t.Errorf("release-configs with an argument: exit 0, want a usage error:\n%s", out)
	}
}

func TestPullBaseRace(t *testing.T) {
	// AC-26: another run's cleanup removes the digest reference between the pull and the tag; the
	// script pulls again and tags.
	r := newRegistry(t)
	r.write("anon-ok", "", 0o644)
	r.write("tag-fail-once", "", 0o644)
	out, err := r.run("pull_request", "main", "", "base=main")
	if err != nil {
		t.Fatalf("err = %v:\n%s", err, out)
	}
	if p := r.callsOf("pull"); len(p) != 2 {
		t.Errorf("pulls = %v, want two", p)
	}
	if got := r.bases(); got != "base ok "+local+"-main "+regImage+":main@"+digestA+"\n" {
		t.Errorf("SIZE_BASES = %q", got)
	}
	if r.ref(local+"-main") != "X" {
		t.Error("the run's base tag is missing")
	}
	r.assertSafeRemovals()
}

func TestPullBaseUsage(t *testing.T) {
	pullScript(t)
	r := newRegistry(t)
	for _, args := range [][]string{{}, {"base"}, {"=main"}, {"base="}} {
		if out, err := r.run("pull_request", "main", "", args...); err == nil {
			t.Errorf("args %q: exit 0, want a usage error:\n%s", args, out)
		}
	}
}
