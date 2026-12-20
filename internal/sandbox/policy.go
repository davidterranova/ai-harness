// Package sandbox is the engine's sandbox for the commands of the check runner (#448, TD-1): bwrap with
// new user, PID, IPC and network namespaces, an environment built from an allowlist, writes limited to
// the checkout, the call's temporary directory and the toolchain caches, and network access only
// through an egress proxy that allows the domains of the job's Policy. Every rule is defined once,
// here (NFR-7). It is a leaf: it imports no domain package.
package sandbox

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
)

// DefaultDomains are on the allowlist of every repository: the Go module proxy and the Go checksum
// database (FR-9).
var DefaultDomains = []string{"proxy.golang.org", "sum.golang.org"}

// EnvAllowed are the variables of the engine's environment a sandboxed command gets; every other one,
// credentials included, is dropped (FR-3, EC-10).
var EnvAllowed = []string{
	"PATH", "HOME", "USER", "LOGNAME", "LANG", "LC_ALL", "LC_CTYPE", "TERM", "TZ", "SHELL",
	"GOROOT", "GOPATH", "GOCACHE", "GOMODCACHE", "GOFLAGS", "GOTOOLCHAIN", "GOPROXY", "GOSUMDB",
	"GOPRIVATE", "GONOSUMDB", "GONOPROXY", "GOEXPERIMENT", "CGO_ENABLED", "GOOS", "GOARCH",
	"CI",
}

// ProxyAddr is where the bridge of `harness sandbox-exec` listens inside the sandbox's own network
// namespace; HTTPS_PROXY and HTTP_PROXY point to it.
const ProxyAddr = "127.0.0.1:3128"

// Policy is the network and environment policy of one job, settled once at the job's start from the
// project.yaml the engine loaded, never from the checkout during a run (TD-8).
type Policy struct {
	// Domains are the allowed hosts: exact names and "*.domain" patterns.
	Domains []string `json:"domains"`
	// Env are the names of the variables a command keeps.
	Env []string `json:"env"`
}

// NewPolicy is the policy of a repository: the defaults plus its extra domains (sandbox.allow_domains),
// which the caller validated.
func NewPolicy(extra []string) Policy {
	domains := slices.Clone(DefaultDomains)
	for _, d := range extra {
		d = strings.ToLower(d)
		if !slices.Contains(domains, d) {
			domains = append(domains, d)
		}
	}
	return Policy{Domains: domains, Env: slices.Clone(EnvAllowed)}
}

// Allows reports whether a connection to host is allowed: a name on the list, or under a "*.domain"
// pattern. An IP address is never allowed (EC-6).
func (p Policy) Allows(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" || net.ParseIP(strings.Trim(host, "[]")) != nil {
		return false
	}
	for _, d := range p.Domains {
		if suffix, ok := strings.CutPrefix(d, "*."); ok {
			if strings.HasSuffix(host, "."+suffix) {
				return true
			}
			continue
		}
		if host == d {
			return true
		}
	}
	return false
}

// ValidateDomain checks one entry of an allowlist: an exact domain or a "*.domain" pattern. A URL, a
// port, an IP address, an empty string and a bare "*" are refused, and the error names key (EC-7).
func ValidateDomain(key, v string) error {
	bad := func(why string) error { return fmt.Errorf("%s: %q is not a domain: %s", key, v, why) }
	name := v
	if rest, ok := strings.CutPrefix(v, "*."); ok {
		name = rest
	}
	switch {
	case strings.TrimSpace(v) == "":
		return bad("it is empty")
	case v == "*" || strings.Contains(name, "*"):
		return bad("only a leading \"*.\" is allowed, as in *.example.com")
	case strings.Contains(v, "://") || strings.ContainsAny(v, "/?#@"):
		return bad("write the host only, not a URL")
	case strings.Contains(v, ":") && net.ParseIP(strings.Trim(v, "[]")) == nil:
		return bad("write the host only, without a port")
	case net.ParseIP(strings.Trim(name, "[]")) != nil:
		return bad("IP addresses are not allowed")
	}
	labels := strings.Split(strings.TrimSuffix(name, "."), ".")
	if len(labels) < 2 {
		return bad("write a full domain, as in registry.npmjs.org")
	}
	for _, l := range labels {
		if l == "" || len(l) > 63 || strings.HasPrefix(l, "-") || strings.HasSuffix(l, "-") {
			return bad("a label is empty, too long or starts or ends with -")
		}
		for _, r := range l {
			if !isLabelRune(r) {
				return bad("only letters, digits, - and . are allowed")
			}
		}
	}
	return nil
}

// isLabelRune reports whether r may appear in a domain label.
func isLabelRune(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-'
}

// WriteFile writes the policy to a new file, readable by its owner only.
func (p Policy) WriteFile(path string) error {
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return fmt.Errorf("write the sandbox policy: %w", err)
	}
	return nil
}

// ReadPolicy reads a policy file the engine wrote.
func ReadPolicy(path string) (Policy, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Policy{}, fmt.Errorf("read the sandbox policy: %w", err)
	}
	var p Policy
	if err := json.Unmarshal(b, &p); err != nil {
		return Policy{}, fmt.Errorf("parse the sandbox policy %s: %w", path, err)
	}
	return p, nil
}
