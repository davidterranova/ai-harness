package agent

import (
	"slices"
	"strings"
	"testing"
)

func TestSecretFor(t *testing.T) {
	tests := map[string]string{
		AuthOAuthToken: "CLAUDE_CODE_OAUTH_TOKEN",
		AuthAPIKey:     "ANTHROPIC_API_KEY",
		"password":     "",
		"":             "",
	}
	for mode, want := range tests {
		if got := SecretFor(mode); got != want {
			t.Errorf("SecretFor(%q) = %q, want %q", mode, got, want)
		}
	}
	if got := CredentialVars(); !slices.Equal(got, []string{"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY"}) {
		t.Errorf("CredentialVars = %v", got)
	}
}

func TestCheckAuthMode(t *testing.T) {
	for _, mode := range []string{"oauth_token", "api_key"} {
		if err := CheckAuthMode(mode); err != nil {
			t.Errorf("CheckAuthMode(%q) = %v", mode, err)
		}
	}
	for _, mode := range []string{"", "password", "OAUTH_TOKEN"} {
		if err := CheckAuthMode(mode); err == nil || !strings.Contains(err.Error(), "oauth_token or api_key") {
			t.Errorf("CheckAuthMode(%q) = %v, want a refusal", mode, err)
		}
	}
}

func TestResolveAuth(t *testing.T) {
	tests := []struct {
		name                 string
		catalog, projectMode string
		want                 string
	}{
		{"project wins over the catalog", AuthOAuthToken, AuthAPIKey, AuthAPIKey},
		{"project sets the catalog's mode", AuthOAuthToken, AuthOAuthToken, AuthOAuthToken},
		{"no project setting falls back to the catalog", AuthOAuthToken, "", AuthOAuthToken},
		{"a catalog default of api_key applies", AuthAPIKey, "", AuthAPIKey},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := (Claude{AuthMode: tc.catalog}).ResolveAuth(tc.projectMode); got != tc.want {
				t.Errorf("ResolveAuth(%q) = %q, want %q", tc.projectMode, got, tc.want)
			}
		})
	}
}

func TestCheckToken(t *testing.T) {
	const (
		oauth  = "sk-ant-oat01-abc"
		apiKey = "sk-ant-api03-abc"
	)
	tests := []struct {
		name, mode, value string
		want              string // "" means accepted
	}{
		{"oauth token", AuthOAuthToken, oauth, ""},
		{"api key", AuthAPIKey, apiKey, ""},
		{"missing oauth token", AuthOAuthToken, "", "CLAUDE_CODE_OAUTH_TOKEN variable is empty in this job"},
		{"missing api key", AuthAPIKey, "", "ANTHROPIC_API_KEY variable is empty in this job"},
		{"wrapped oauth token", AuthOAuthToken, "sk-ant-oat01-ab\ncd", "spaces or line breaks"},
		{"api key with a trailing newline", AuthAPIKey, apiKey + " \n", "spaces or line breaks"},
		{"api key where a token is expected", AuthOAuthToken, apiKey, "looks like an api_key credential"},
		{"token where an api key is expected", AuthAPIKey, oauth, "looks like an oauth_token credential"},
		{"garbage for a token", AuthOAuthToken, "hunter2", "does not start with sk-ant-oat01-"},
		{"garbage for an api key", AuthAPIKey, "hunter2", "does not start with sk-ant-api03-"},
		{"unknown mode", "password", oauth, "oauth_token or api_key"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckToken(tc.mode, tc.value)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("CheckToken = %v, want it accepted", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("CheckToken = %v, want an error containing %q", err, tc.want)
			}
			// The prefix is public; the rest of the value never appears.
			if tc.value != "" && strings.Contains(err.Error(), tc.value) {
				t.Errorf("the message must not echo the credential: %v", err)
			}
		})
	}
}

// The whole message, since its words are what sends an operator to the right place: what the engine
// sees, both causes in the order to check them, and the doc (#496). The other cases keep their text.
func TestCheckTokenMessages(t *testing.T) {
	tests := []struct {
		name, mode, value, want string
	}{
		{"empty oauth token", AuthOAuthToken, "",
			"the CLAUDE_CODE_OAUTH_TOKEN variable is empty in this job: either the workflow does not pass the CLAUDE_CODE_OAUTH_TOKEN secret to the job, " +
				"or the secret does not reach this repository (for example a user-level secret, which does not reach organisation repositories); see docs/onboarding.md"},
		{"empty api key", AuthAPIKey, "",
			"the ANTHROPIC_API_KEY variable is empty in this job: either the workflow does not pass the ANTHROPIC_API_KEY secret to the job, " +
				"or the secret does not reach this repository (for example a user-level secret, which does not reach organisation repositories); see docs/onboarding.md"},
		{"oauth token with a line break", AuthOAuthToken, "sk-ant-oat01-ab\ncd",
			"the CLAUDE_CODE_OAUTH_TOKEN secret contains spaces or line breaks (18 characters); re-enter it as one line"},
		{"api key where a token is expected", AuthOAuthToken, "sk-ant-api03-abc",
			"the CLAUDE_CODE_OAUTH_TOKEN secret does not start with sk-ant-oat01-, as a credential of claude.auth oauth_token does: " +
				"it looks like an api_key credential, so set claude.auth to api_key in .ai-harness/project.yaml or store the right secret"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckToken(tc.mode, tc.value)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("CheckToken = %v\nwant %s", err, tc.want)
			}
		})
	}
}

func TestChildEnvKeepsOnlyTheChosenCredential(t *testing.T) {
	env := []string{"PATH=/bin", "ANTHROPIC_API_KEY=k", "CLAUDE_CODE_OAUTH_TOKEN=t", "ANTHROPIC_API_KEY_EXTRA=x", "HOME=/h"}
	tests := []struct {
		name, mode string
		want       []string
	}{
		{"oauth token", AuthOAuthToken, []string{"PATH=/bin", "CLAUDE_CODE_OAUTH_TOKEN=t", "ANTHROPIC_API_KEY_EXTRA=x", "HOME=/h"}},
		{"api key", AuthAPIKey, []string{"PATH=/bin", "ANTHROPIC_API_KEY=k", "ANTHROPIC_API_KEY_EXTRA=x", "HOME=/h"}},
		{"no mode leaves the environment", "", env},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ChildEnv(env, tc.mode); !slices.Equal(got, tc.want) {
				t.Errorf("ChildEnv = %v, want %v", got, tc.want)
			}
		})
	}
	if len(env) != 5 {
		t.Error("ChildEnv changed its input")
	}
}
