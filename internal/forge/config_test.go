package forge

import (
	"reflect"
	"testing"
)

// C8: repositories onboarded before Inc 9 set GITEA_*; they keep working without re-onboarding.
func TestConfigFromEnv(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr bool
	}{
		{
			name: "GITEA_* only, as onboarded before Inc 9",
			env:  map[string]string{"GITEA_URL": "https://git.example", "GITEA_TOKEN": "g", "GITEA_REPO": "o/r"},
			want: Config{Kind: KindGitea, URL: "https://git.example", Token: "g", Repo: "o/r"},
		},
		{
			name: "FORGE_* only",
			env:  map[string]string{"FORGE_KIND": "github", "FORGE_URL": "https://github.com", "FORGE_TOKEN": "f", "FORGE_REPO": "o/r"},
			want: Config{Kind: KindGitHub, URL: "https://github.com", Token: "f", Repo: "o/r"},
		},
		{
			name: "FORGE_* wins over GITEA_*, each variable on its own",
			env:  map[string]string{"FORGE_TOKEN": "f", "GITEA_TOKEN": "g", "GITEA_URL": "https://git.example", "FORGE_REPO": "o/new", "GITEA_REPO": "o/old"},
			want: Config{Kind: KindGitea, URL: "https://git.example", Token: "f", Repo: "o/new"},
		},
		{
			name: "a GitHub App",
			env:  map[string]string{"FORGE_KIND": "github", "FORGE_URL": "https://github.com", "FORGE_REPO": "o/r", "FORGE_APP_ID": " 1234 ", "FORGE_APP_KEY": "-----BEGIN RSA PRIVATE KEY-----"},
			want: Config{Kind: KindGitHub, URL: "https://github.com", Repo: "o/r", AppID: "1234", AppKey: "-----BEGIN RSA PRIVATE KEY-----"},
		},
		{
			name: "the kind is read case-insensitively",
			env:  map[string]string{"FORGE_KIND": " Gitea "},
			want: Config{Kind: KindGitea},
		},
		{
			name:    "an unknown kind",
			env:     map[string]string{"FORGE_KIND": "gitlab"},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ConfigFromEnv(func(k string) string { return tt.env[k] })
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("config = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestConfigForRepo(t *testing.T) {
	base := Config{Kind: KindGitea, URL: "https://git.example", Token: "t", Repo: "o/a", Exclusive: []string{"status"}}
	got := base.ForRepo("o/b")
	if got.Repo != "o/b" || got.Token != "t" || got.URL != base.URL || base.Repo != "o/a" {
		t.Errorf("ForRepo = %+v (base %+v)", got, base)
	}
}

func TestTokenVarsCoverEveryTokenName(t *testing.T) {
	// ConfigFromEnv reads the token from FORGE_TOKEN or GITEA_TOKEN, and the App key that mints one
	// from FORGE_APP_KEY: all must be stripped from agents.
	for _, name := range []string{"FORGE_TOKEN", "GITEA_TOKEN", "FORGE_APP_KEY"} {
		found := false
		for _, v := range TokenVars {
			found = found || v == name
		}
		if !found {
			t.Errorf("TokenVars misses %s", name)
		}
	}
}
