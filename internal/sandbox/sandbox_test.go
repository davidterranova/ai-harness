package sandbox

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TD-8, EC-7, AC-10: an entry is an exact domain or a *.domain pattern; anything else is refused with
// its key.
func TestValidateDomain(t *testing.T) {
	tests := []struct {
		v    string
		want string // "" when valid
	}{
		{"registry.npmjs.org", ""},
		{"*.example.com", ""},
		{"Example.COM", ""},
		{"", "empty"},
		{"  ", "empty"},
		{"*", "leading"},
		{"*.*.com", "leading"},
		{"a.*.com", "leading"},
		{"https://registry.npmjs.org", "URL"},
		{"registry.npmjs.org/path", "URL"},
		{"registry.npmjs.org:443", "port"},
		{"10.0.0.1", "IP"},
		{"::1", "IP"},
		{"*.10.0.0.1", "IP"},
		{"localhost", "full domain"},
		{"exa_mple.com", "letters"},
		{"-a.com", "label"},
	}
	for _, tt := range tests {
		t.Run(tt.v, func(t *testing.T) {
			err := ValidateDomain("sandbox.allow_domains[2]", tt.v)
			if tt.want == "" {
				if err != nil {
					t.Errorf("err = %v, want valid", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), "sandbox.allow_domains[2]") {
				t.Errorf("err = %v, want %q and the key", err, tt.want)
			}
		})
	}
}

// FR-8, FR-9, EC-6: the defaults and the repository's domains are allowed, nothing else, and never an IP.
func TestPolicyAllows(t *testing.T) {
	p := NewPolicy([]string{"registry.npmjs.org", "*.example.com"})
	tests := map[string]bool{
		"proxy.golang.org":      true,
		"sum.golang.org":        true,
		"SUM.golang.org.":       true,
		"registry.npmjs.org":    true,
		"a.example.com":         true,
		"a.b.example.com":       true,
		"example.com":           false,
		"evilexample.com":       false,
		"golang.org":            false,
		"git.example.org":       false,
		"127.0.0.1":             false,
		"[::1]":                 false,
		"":                      false,
		"proxy.golang.org.evil": false,
	}
	for host, want := range tests {
		if got := p.Allows(host); got != want {
			t.Errorf("Allows(%q) = %t, want %t", host, got, want)
		}
	}
}

// FR-22, AC-34: HiddenPaths covers the host's temporary directory it is given and the Claude
// configuration of home when it exists, and leaves out a path that is missing, so bwrap needs no mount
// point on the read-only root.
func TestHiddenPathsSkipsMissing(t *testing.T) {
	tests := []struct {
		name   string
		make   []string
		hidden []string
	}{
		{"fresh home", nil, nil},
		{"both exist", []string{".claude", ".config/claude"}, []string{".claude", ".config/claude"}},
		{"only .claude", []string{".claude"}, []string{".claude"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hostTmp, home, run := t.TempDir(), t.TempDir(), t.TempDir()
			for _, m := range tt.make {
				if err := os.MkdirAll(filepath.Join(home, m), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			want := []string{hostTmp, run}
			for _, h := range tt.hidden {
				want = append(want, filepath.Join(home, h))
			}
			if got := HiddenPaths(hostTmp, run, home); !slices.Equal(got, want) {
				t.Errorf("HiddenPaths = %v, want %v", got, want)
			}
			if got := HiddenPaths(hostTmp, filepath.Join(run, "missing"), ""); !slices.Equal(got, []string{hostTmp}) {
				t.Errorf("a missing run directory is hidden: %v", got)
			}
		})
	}
}

// TD-1, FR-11: the bwrap arguments: the namespaces, the read-only root, the hidden paths before the
// writable ones, the checkout's read-only paths after it, a cleared environment with only the
// allowlisted variables, and sandbox-exec running the command.
func TestBwrapArgs(t *testing.T) {
	s := Spec{
		Bwrap: "/usr/bin/bwrap", Exe: "/opt/harness", Policy: NewPolicy(nil),
		Env: []string{"PATH=/bin", "HOME=/home/u", "FORGE_TOKEN=secret", "CLAUDE_CODE_OAUTH_TOKEN=secret", "GOFLAGS=-mod=mod"},
		Dir: "/w/repo", Tmp: "/run/x/check-1", Caches: []string{"/home/u/.cache"},
		Hidden: []string{"/run/x", "/home/u/.claude", "/home/u/.config/claude"}, Socket: "/run/x/proxy.sock",
		Args: []string{"sh", "-c", "go test ./..."},
	}
	args := s.BwrapArgs()
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"--unshare-user --unshare-pid --unshare-ipc --unshare-net",
		"--die-with-parent --new-session",
		"--ro-bind / /",
		"--tmpfs /run/x",
		"--tmpfs /home/u/.claude",
		"--tmpfs /home/u/.config/claude",
		"--bind /w/repo /w/repo",
		"--bind /run/x/check-1 /run/x/check-1",
		"--bind /home/u/.cache /home/u/.cache",
		"--tmpfs /w/repo/.claude --remount-ro /w/repo/.claude",
		"--bind /run/x/proxy.sock /run/x/proxy.sock",
		"--ro-bind /opt/harness /opt/harness",
		"--clearenv",
		"--setenv PATH /bin",
		"--setenv GOFLAGS -mod=mod",
		"--setenv HTTPS_PROXY http://127.0.0.1:3128",
		"--setenv TMPDIR /run/x/check-1",
		"--chdir /w/repo",
		"-- /opt/harness sandbox-exec --socket /run/x/proxy.sock -- sh -c go test ./...",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("args lack %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "secret") || strings.Contains(joined, "FORGE_TOKEN") {
		t.Errorf("args hold a credential: %s", joined)
	}
	// The order: hidden before writable before read-only.
	idx := func(s string) int { return slices.Index(args, s) }
	if idx("--tmpfs") > idx("--bind") || idx("--bind") > idx("--remount-ro") || idx("--remount-ro") > idx("--clearenv") {
		t.Errorf("the mounts are out of order: %s", joined)
	}
	cmd := Command(context.Background(), s)
	if cmd.Path != "/usr/bin/bwrap" || !slices.Equal(cmd.Env, []string{"PATH=/bin"}) {
		t.Errorf("command = %s, env %q; want bwrap with PATH only", cmd.Path, cmd.Env)
	}
}

// #547 FR-1, FR-2, EC-10: a read-only path outside the checkout is bound at its own path with
// --ro-bind-try, after every tmpfs of the hidden paths and the writable binds, before the checkout's
// read-only paths; a spec without one binds none.
func TestBwrapArgsReadOnly(t *testing.T) {
	d := t.TempDir()
	texts := "/tmp/harness-text-1"
	s := Spec{Dir: d, Tmp: "/tmp/ai-harness-hook-1/tmp", Hidden: []string{"/tmp", "/run/x"}, ReadOnly: []string{texts, ""}}
	args := s.BwrapArgs()
	bind := slices.Index(args, "--ro-bind-try")
	if bind < 0 || !slices.Equal(args[bind:bind+3], []string{"--ro-bind-try", texts, texts}) {
		t.Fatalf("args lack --ro-bind-try %s %s: %q", texts, texts, args)
	}
	if n := strings.Count(strings.Join(args, "\n"), "--ro-bind-try"); n != 1 {
		t.Errorf("%d --ro-bind-try, want 1 (an empty path binds nothing): %q", n, args)
	}
	for i, a := range args {
		if (a == "--tmpfs" && args[i+1] != filepath.Join(d, ".claude")) || a == "--bind" {
			if i > bind {
				t.Errorf("%s %s comes after the read-only bind: %q", a, args[i+1], args)
			}
		}
	}
	if ro := slices.Index(args, "--remount-ro"); ro < bind {
		t.Errorf("the checkout's read-only paths come before the read-only bind: %q", args)
	}
	if joined := strings.Join(Spec{Dir: d}.BwrapArgs(), " "); strings.Contains(joined, "--ro-bind-try") {
		t.Errorf("a spec without read-only paths binds one: %s", joined)
	}
}

// FR-11, AC-11: .claude, .git/config and .git/hooks are read-only whether or not they exist, so a
// command cannot create them in the writable checkout; a checkout with no .git directory gets no
// mount under it.
func TestBwrapArgsReadOnlyInCheckout(t *testing.T) {
	tests := []struct {
		name  string
		dirs  []string
		files []string
		want  []string
	}{
		{
			name:  "all exist",
			dirs:  []string{".claude", ".git/hooks"},
			files: []string{".git/config"},
			want: []string{
				"--ro-bind {d}/.claude {d}/.claude",
				"--ro-bind {d}/.git/config {d}/.git/config",
				"--ro-bind {d}/.git/hooks {d}/.git/hooks",
			},
		},
		{
			name: "a .git with no config, no hooks, and no .claude",
			dirs: []string{".git"},
			want: []string{
				"--tmpfs {d}/.claude --remount-ro {d}/.claude",
				"--ro-bind /dev/null {d}/.git/config",
				"--tmpfs {d}/.git/hooks --remount-ro {d}/.git/hooks",
			},
		},
		{
			name: "no .git directory",
			want: []string{"--tmpfs {d}/.claude --remount-ro {d}/.claude"},
		},
		{
			name:  "a .git file (a worktree)",
			files: []string{".git"},
			want:  []string{"--tmpfs {d}/.claude --remount-ro {d}/.claude"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := t.TempDir()
			for _, p := range tt.dirs {
				if err := os.MkdirAll(filepath.Join(d, p), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			for _, p := range tt.files {
				if err := os.WriteFile(filepath.Join(d, p), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			var want []string
			for _, w := range tt.want {
				want = append(want, strings.Fields(strings.ReplaceAll(w, "{d}", d))...)
			}
			if got := readOnlyArgs(d); !slices.Equal(got, want) {
				t.Errorf("readOnlyArgs =\n%q\nwant\n%q", got, want)
			}
			if joined := strings.Join(Spec{Dir: d}.BwrapArgs(), " "); strings.Contains(joined, "--ro-bind-try") {
				t.Errorf("a read-only path is bound with --ro-bind-try: %s", joined)
			}
		})
	}
}

// TD-9, EC-1, EC-2, EC-3, AC-16, AC-17, AC-18: the probe classifies why the sandbox cannot start.
func TestProbe(t *testing.T) {
	found := func(string) (string, error) { return "/usr/bin/bwrap", nil }
	exitErr := func() error {
		err := exec.Command("false").Run()
		return err
	}()
	tests := []struct {
		name string
		sys  System
		want []string // "" for success
	}{
		{"not linux", System{GOOS: "darwin"}, []string{"agents need a Linux runner", "darwin"}},
		{"no bwrap", System{GOOS: "linux", LookPath: func(string) (string, error) { return "", exec.ErrNotFound }},
			[]string{"bwrap is not installed", "bubblewrap", "runners.agent.setup"}},
		{"user namespaces denied", System{GOOS: "linux", LookPath: found, Run: func(context.Context, string, []string) ([]byte, error) {
			return []byte("bwrap: setting up uid map: Permission denied\n"), exitErr
		}}, []string{"denies user namespaces", "kernel.apparmor_restrict_unprivileged_userns", "user.max_user_namespaces",
			// EC-17: both remedies for a job container.
			"--security-opt seccomp=unconfined --security-opt apparmor=unconfined --security-opt systempaths=unconfined", "--privileged"}},
		{"loopback refused", System{GOOS: "linux", LookPath: found, Run: func(context.Context, string, []string) ([]byte, error) {
			return []byte("bwrap: loopback: Failed RTM_NEWADDR: Operation not permitted\n"), exitErr
		}}, []string{"denies user namespaces", "--privileged", "restrict_userns"}},
		{"other failure", System{GOOS: "linux", LookPath: found, Run: func(context.Context, string, []string) ([]byte, error) {
			return []byte("bwrap: Can't mount proc\n"), exitErr
		}}, []string{"bwrap failed", "Can't mount proc"}},
		{"bwrap does not run", System{GOOS: "linux", LookPath: found, Run: func(context.Context, string, []string) ([]byte, error) {
			return nil, errors.New("exec format error")
		}}, []string{"bwrap did not run"}},
		{"works", System{GOOS: "linux", LookPath: found, Run: func(_ context.Context, _ string, args []string) ([]byte, error) {
			if !slices.Contains(args, "--unshare-net") || args[len(args)-1] != "true" || args[len(args)-2] != "--" {
				return nil, fmt.Errorf("args %q", args)
			}
			return nil, nil
		}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path, err := Probe(context.Background(), tt.sys, Spec{Dir: "/w", Tmp: "/t", Exe: "/x", Policy: NewPolicy(nil), Args: []string{"sh"}})
			if tt.want == nil {
				if err != nil || path != "/usr/bin/bwrap" {
					t.Errorf("Probe = %q, %v; want bwrap", path, err)
				}
				return
			}
			var se *Error
			if !errors.As(err, &se) {
				t.Fatalf("err = %v, want a *Error", err)
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("err = %v, want %q", err, w)
				}
			}
		})
	}
}

// NFR-7, A-1: the one file of container options keeps both measured sets, and a missing or empty set
// is an error, not an empty option string.
func TestContainerOptions(t *testing.T) {
	for name, want := range map[string]string{
		Unconfined: "--security-opt seccomp=unconfined --security-opt apparmor=unconfined --security-opt systempaths=unconfined",
		Privileged: "--privileged",
	} {
		got, err := ContainerOptions(name)
		if err != nil || got != want {
			t.Errorf("ContainerOptions(%q) = %q, %v; want %q", name, got, err, want)
		}
	}
	tests := []struct{ name, src, set, want, err string }{
		{"comment and blank lines", "# x: y\n\na: --b c\n", "a", "--b c", ""},
		{"a comment does not count", "# a: --x\n", "a", "", `no container options "a"`},
		{"missing", "b: --x\n", "a", "", `no container options "a"`},
		{"empty", "a:   \n", "a", "", `container options "a" are empty`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseContainerOptions(tt.src, tt.set)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("err = %v, want %q", err, tt.err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("= %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

// startProxy serves a Proxy of policy on a TCP loopback listener, and returns an HTTP client that goes
// through it and the listener's address. The proxy's logic does not depend on the listener, and a TCP one
// works where Unix sockets are refused, as in the engine's own sandbox; TestProxyListen covers the socket.
func startProxy(t *testing.T, p Policy, dial func(ctx context.Context, network, addr string) (net.Conn, error)) (*http.Client, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	px := &Proxy{Policy: p, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Dial: dial}
	px.Serve(ln)
	t.Cleanup(func() { _ = px.Close() })
	addr := ln.Addr().String()
	client := &http.Client{Transport: &http.Transport{
		Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: "proxy"}),
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		},
	}}
	return client, addr
}

// skipWithoutUnixSockets skips t when the kernel refuses a Unix socket, as the seccomp filter of the
// engine's own sandbox does (EC-14 of #444): the engine's checks of this repository run there. CI and
// `make test-sandbox-it` run outside it, so they still run the test in full. cmd/harness's tests hold
// a copy (test packages cannot share it): keep the two in step.
func skipWithoutUnixSockets(t *testing.T) {
	t.Helper()
	ln, err := net.Listen("unix", filepath.Join(t.TempDir(), "probe.sock"))
	if err != nil {
		t.Skipf("Unix sockets are refused here (the engine's sandbox?): %v", err)
	}
	_ = ln.Close()
}

// #461 NFR-1, EC-6: the engine sets HARNESS_BASE itself, after the filtered environment, so the run's
// value wins; an inherited one never passes, as the allowlist does not name it.
func TestBwrapArgsSetTheRunsBase(t *testing.T) {
	if slices.Contains(EnvAllowed, BaseVar) {
		t.Fatalf("EnvAllowed names %s", BaseVar)
	}
	if env := BaseEnv(""); env != nil {
		t.Errorf("BaseEnv(\"\") = %q, want none", env)
	}
	spec := Spec{Policy: NewPolicy(nil), Env: []string{"PATH=/bin", "HARNESS_BASE=HEAD"}, Set: BaseEnv("feature/x"), Dir: t.TempDir(), Tmp: t.TempDir()}
	args := strings.Join(spec.BwrapArgs(), "\n")
	if strings.Contains(args, "HARNESS_BASE\nHEAD") {
		t.Errorf("the inherited HARNESS_BASE passed:\n%s", args)
	}
	set := strings.Index(args, "--setenv\nHARNESS_BASE\norigin/feature/x\n")
	path := strings.Index(args, "--setenv\nPATH\n/bin\n")
	if set < 0 || path < 0 || set < path || set > strings.Index(args, "--setenv\nHTTPS_PROXY") {
		t.Errorf("HARNESS_BASE is not set after the filtered environment and before the proxy:\n%s", args)
	}
}

// The proxy's socket is a Unix socket only its owner can use.
func TestProxyListen(t *testing.T) {
	skipWithoutUnixSockets(t)
	sock := filepath.Join(t.TempDir(), "proxy.sock")
	px := &Proxy{Policy: NewPolicy(nil), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if err := px.Listen(sock); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = px.Close() })
	st, err := os.Stat(sock)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode()&os.ModeSocket == 0 || st.Mode().Perm() != 0o600 {
		t.Errorf("socket mode %v, want a socket with 0600", st.Mode())
	}
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatalf("dial the socket: %v", err)
	}
	_ = c.Close()
}

// FR-8, EC-6, AC-22: the egress proxy forwards to allowed hosts only; it refuses an IP literal and a
// host off the list, and a redirect to such a host is a new request it refuses.
func TestProxy(t *testing.T) {
	off := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "off") }))
	defer off.Close()
	allowed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "http://evil.example.org/x", http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer allowed.Close()
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "tls") }))
	defer tls.Close()
	// Names resolve to the test servers: registry.test.dev → allowed, secure.test.dev → tls, others → off.
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, _ := net.SplitHostPort(addr)
		target := off.Listener.Addr().String()
		switch host {
		case "registry.test.dev":
			target = allowed.Listener.Addr().String()
		case "secure.test.dev":
			target = tls.Listener.Addr().String()
		}
		return (&net.Dialer{}).DialContext(ctx, network, target)
	}
	client, addr := startProxy(t, NewPolicy([]string{"registry.test.dev", "secure.test.dev"}), dial)
	client.CheckRedirect = nil

	get := func(u string) (int, string, error) {
		resp, err := client.Get(u)
		if err != nil {
			return 0, "", err
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b), nil
	}
	if code, body, err := get("http://registry.test.dev/"); err != nil || code != 200 || body != "ok" {
		t.Errorf("allowed host: %d %q %v", code, body, err)
	}
	if code, _, err := get("http://evil.example.org/"); err != nil || code != http.StatusForbidden {
		t.Errorf("host off the list: %d %v, want 403", code, err)
	}
	if code, _, err := get("http://" + off.Listener.Addr().String() + "/"); err != nil || code != http.StatusForbidden {
		t.Errorf("IP literal: %d %v, want 403", code, err)
	}
	if code, _, err := get("http://registry.test.dev/redirect"); err != nil || code != http.StatusForbidden {
		t.Errorf("redirect off the list: %d %v, want 403", code, err)
	}

	// CONNECT: allowed for an allowed host, refused for another.
	connect := func(host string) string {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		_, _ = fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", host, host)
		line, _ := bufio.NewReader(c).ReadString('\n')
		return line
	}
	if line := connect("secure.test.dev:443"); !strings.Contains(line, "200") {
		t.Errorf("CONNECT to an allowed host: %q", line)
	}
	if line := connect("evil.example.org:443"); !strings.Contains(line, "403") {
		t.Errorf("CONNECT to a host off the list: %q", line)
	}
	if line := connect("127.0.0.1:443"); !strings.Contains(line, "403") {
		t.Errorf("CONNECT to an IP: %q", line)
	}
}

// The policy file round-trips.
func TestPolicyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	p := NewPolicy([]string{"a.example.com"})
	if err := p.WriteFile(path); err != nil {
		t.Fatal(err)
	}
	got, err := ReadPolicy(path)
	if err != nil || !slices.Equal(got.Domains, p.Domains) || !slices.Equal(got.Env, EnvAllowed) {
		t.Errorf("ReadPolicy = %+v, %v", got, err)
	}
	if _, err := ReadPolicy(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Error("a missing policy file reads")
	}
}
