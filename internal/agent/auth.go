package agent

import (
	"fmt"
	"slices"
	"strings"
)

// The ways a repository can give Claude its credential (O3 of docs/plans/own-runtime.md).
const (
	// AuthOAuthToken is a subscription token from `claude setup-token`.
	AuthOAuthToken = "oauth_token"
	// AuthAPIKey is an Anthropic API key.
	AuthAPIKey = "api_key"
)

// AuthModes lists the credential modes, the default first.
var AuthModes = []string{AuthOAuthToken, AuthAPIKey}

// authModes maps a mode to the environment variable (and Actions secret) that carries its
// credential, and to the prefix every credential of that kind starts with.
var authModes = map[string]struct{ secret, prefix string }{
	AuthOAuthToken: {secret: "CLAUDE_CODE_OAUTH_TOKEN", prefix: "sk-ant-oat01-"},
	AuthAPIKey:     {secret: "ANTHROPIC_API_KEY", prefix: "sk-ant-api03-"},
}

// CheckAuthMode accepts one of AuthModes.
func CheckAuthMode(mode string) error {
	if slices.Contains(AuthModes, mode) {
		return nil
	}
	return fmt.Errorf("%q must be %s", mode, strings.Join(AuthModes, " or "))
}

// SecretFor returns the variable that carries the credential of a mode, or "" for an unknown mode.
func SecretFor(mode string) string { return authModes[mode].secret }

// CredentialVars returns the variables that can carry a Claude credential, one per mode.
func CredentialVars() []string {
	out := make([]string, len(AuthModes))
	for i, m := range AuthModes {
		out[i] = authModes[m].secret
	}
	return out
}

// ResolveAuth returns the credential mode a repository runs with: the one its project.yaml sets,
// else the catalog's default.
func (c Claude) ResolveAuth(project string) string {
	if project != "" {
		return project
	}
	return c.AuthMode
}

// ProxiedEnv returns env, already passed through ChildEnv for mode, with the mode's credential replaced
// by the proxy's nonce and ANTHROPIC_BASE_URL pointing to the proxy (TD-3): the claude process never
// holds the credential.
func ProxiedEnv(env []string, mode string, p ProxyCredential) []string {
	secret := SecretFor(mode)
	out := make([]string, 0, len(env)+2)
	for _, kv := range env {
		if !strings.HasPrefix(kv, secret+"=") && !strings.HasPrefix(kv, "ANTHROPIC_BASE_URL=") {
			out = append(out, kv)
		}
	}
	return append(out, secret+"="+p.Nonce, "ANTHROPIC_BASE_URL="+p.BaseURL)
}

// Credential returns the credential of mode in env, "" when it has none.
func Credential(env []string, mode string) string {
	secret := SecretFor(mode)
	if secret == "" {
		return ""
	}
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, secret+"="); ok {
			return v
		}
	}
	return ""
}

// ChildEnv returns env with the credentials of every mode but the given one removed: the CLI
// prefers ANTHROPIC_API_KEY when both are set, so a leftover key would silently override a
// subscription token. An empty mode leaves env as it is.
func ChildEnv(env []string, mode string) []string {
	if mode == "" {
		return env
	}
	keep := SecretFor(mode)
	var drop []string
	for _, v := range CredentialVars() {
		if v != keep {
			drop = append(drop, v+"=")
		}
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !slices.ContainsFunc(drop, func(p string) bool { return strings.HasPrefix(kv, p) }) {
			out = append(out, kv)
		}
	}
	return out
}
