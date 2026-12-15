package main

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func envOf(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestOperatorTargetsOpenEachPlatformWithItsCredentials(t *testing.T) {
	vars := map[string]string{
		"ONBOARD_GITEA_TOKEN": "gitea-secret", "ONBOARD_GITHUB_TOKEN": "github-secret",
		"ONBOARD_GITHUB_APP_ID": " 42 ", "ONBOARD_GITHUB_APP_KEY": "pem-secret",
	}
	tests := map[string]struct {
		platform string
		want     forge.Config
		appID    string
	}{
		"gitea": {"gitea", forge.Config{Kind: "gitea", URL: "https://git.example", Token: "gitea-secret", Repo: "homelab/x"}, ""},
		"github": {"github", forge.Config{Kind: "github", URL: "https://github.com", Token: "github-secret", Repo: "homelab/x",
			AppID: "42", AppKey: "pem-secret"}, "42"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			var got forge.Config
			o := operatorTargets{giteaURL: "https://git.example", getenv: envOf(vars),
				open: func(c forge.Config) (forge.Admin, error) { got = c; return nil, errors.New("stop") }}
			if _, err := o.Open(tc.platform, "homelab/x"); err == nil {
				t.Fatal("the open error was swallowed")
			}
			if got.Kind != tc.want.Kind || got.URL != tc.want.URL || got.Token != tc.want.Token || got.Repo != tc.want.Repo ||
				got.AppID != tc.want.AppID || got.AppKey != tc.want.AppKey || len(got.Exclusive) == 0 {
				t.Fatalf("opened %+v, want %+v", got, tc.want)
			}
			if o.AppID(tc.platform) != tc.appID {
				t.Fatalf("AppID = %q", o.AppID(tc.platform))
			}
		})
	}
}

func TestOperatorTargetsNameTheMissingCredentials(t *testing.T) {
	tests := map[string]struct {
		platform string
		vars     map[string]string
		want     []string
	}{
		"all of gitea":               {"gitea", map[string]string{"ONBOARD_GITEA_TOKEN": "t"}, nil},
		"gitea without its token":    {"gitea", map[string]string{"ONBOARD_GITHUB_TOKEN": "t"}, []string{"ONBOARD_GITEA_TOKEN"}},
		"all of github":              {"github", map[string]string{"ONBOARD_GITHUB_TOKEN": "t", "ONBOARD_GITHUB_APP_ID": "1", "ONBOARD_GITHUB_APP_KEY": "k"}, nil},
		"github without the app key": {"github", map[string]string{"ONBOARD_GITHUB_TOKEN": "t", "ONBOARD_GITHUB_APP_ID": "1"}, []string{"ONBOARD_GITHUB_APP_KEY"}},
		"github with a blank id":     {"github", map[string]string{"ONBOARD_GITHUB_TOKEN": "t", "ONBOARD_GITHUB_APP_ID": " ", "ONBOARD_GITHUB_APP_KEY": "k"}, []string{"ONBOARD_GITHUB_APP_ID"}},
		"github with nothing":        {"github", nil, []string{"ONBOARD_GITHUB_TOKEN", "ONBOARD_GITHUB_APP_ID", "ONBOARD_GITHUB_APP_KEY"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := operatorTargets{getenv: envOf(tc.vars)}.Missing(tc.platform)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("Missing = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestOperatorTargetsListTheirSecrets(t *testing.T) {
	o := operatorTargets{getenv: envOf(map[string]string{"ONBOARD_GITEA_TOKEN": "a", "ONBOARD_GITHUB_TOKEN": "b", "ONBOARD_GITHUB_APP_KEY": "c", "HARNESS_DOWNLOAD_TOKEN": "d"})}
	if got := o.Secrets(); !slices.Equal(got, []string{"a", "b", "c", "d"}) {
		t.Fatalf("Secrets = %v", got)
	}
}

func TestOnboardRequestNeedsItsArguments(t *testing.T) {
	tests := map[string]struct {
		args []string
		want string
	}{
		"no issue":                {nil, "--issue is required"},
		"a new issue, no opener":  {[]string{"--issue", "5"}, "--opener"},
		"an unknown flag":         {[]string{"--issue", "5", "--bogus"}, "bogus"},
		"ai-harness not on Gitea": {[]string{"--issue", "5", "--comment", "5001"}, "ai-harness is on Gitea"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			err := runOnboardRequest(context.Background(), tc.args, io.Discard, io.Discard,
				envOf(map[string]string{"FORGE_KIND": "github", "HARNESS_HOME": "../../harness"}))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}
