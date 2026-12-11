package forge

import (
	"fmt"
	"slices"
	"strings"
)

// Platform kinds.
const (
	KindGitea  = "gitea"
	KindGitHub = "github"
)

// Kinds are the platforms the harness knows.
var Kinds = []string{KindGitea, KindGitHub}

// TokenVars are the environment variables that may hold the platform token or the key that mints
// one. Agents and the checks they run never get any of them (D5).
var TokenVars = []string{"FORGE_TOKEN", "GITEA_TOKEN", "FORGE_APP_KEY"}

// Config says which repository of which platform an adapter talks to.
type Config struct {
	Kind  string // KindGitea or KindGitHub
	URL   string // the platform's web URL, e.g. https://git.example.com or https://github.com
	Token string
	Repo  string // owner/name
	// AppID and AppKey (the PEM private key) authenticate as a GitHub App instead of Token: the
	// adapter mints installation tokens from them (G14).
	AppID, AppKey string
	// Exclusive are the label scopes the adapter keeps exclusive; the domain names them.
	Exclusive []string
}

// ConfigFromEnv reads FORGE_KIND, FORGE_URL, FORGE_TOKEN and FORGE_REPO, and FORGE_APP_ID and
// FORGE_APP_KEY for a GitHub App. Each of the first four falls back to its GITEA_* name, which
// repositories onboarded before Inc 9 still set, and the kind defaults to Gitea. Nothing is
// required here: the adapter says what it needs.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	read := func(name string) string {
		if v := getenv("FORGE_" + name); v != "" {
			return v
		}
		return getenv("GITEA_" + name)
	}
	cfg := Config{
		Kind:   strings.ToLower(strings.TrimSpace(getenv("FORGE_KIND"))),
		URL:    read("URL"),
		Token:  read("TOKEN"),
		Repo:   read("REPO"),
		AppID:  strings.TrimSpace(getenv("FORGE_APP_ID")),
		AppKey: getenv("FORGE_APP_KEY"),
	}
	if cfg.Kind == "" {
		cfg.Kind = KindGitea
	}
	if !slices.Contains(Kinds, cfg.Kind) {
		return Config{}, fmt.Errorf("FORGE_KIND %q: want one of %s", cfg.Kind, strings.Join(Kinds, ", "))
	}
	return cfg, nil
}

// ForRepo returns the configuration for another repository of the same platform.
func (c Config) ForRepo(repo string) Config {
	c.Repo = repo
	return c
}
