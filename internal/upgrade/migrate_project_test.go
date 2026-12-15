package upgrade

import (
	"reflect"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

func TestWithMigration(t *testing.T) {
	goMigration := Migration{
		AgentRunsOn: []string{"agent"}, SyncRunsOn: []string{"ubuntu-latest"},
		AgentContainer: GoAgentContainer, AgentSetup: []string{goLintSetup}, ClaudeAuth: "oauth_token",
	}
	baseMigration := Migration{AgentRunsOn: []string{"self-hosted", "arm64"}, SyncRunsOn: []string{"self-hosted"}, ClaudeAuth: "oauth_token"}
	tests := []struct {
		name       string
		raw        string
		m          Migration
		runnersSet bool
		wantPrefix string // the file keeps all of it
		want       project.Runners
		wantAuth   string
		wantErr    string
	}{
		{
			name:       "appends runners and claude.auth, keeping every comment",
			raw:        customProject,
			m:          goMigration,
			wantPrefix: customProject,
			want: project.Runners{
				Agent: project.Runner{RunsOn: []string{"agent"}, Container: GoAgentContainer, Setup: []string{goLintSetup}},
				Sync:  project.Runner{RunsOn: []string{"ubuntu-latest"}},
			},
			wantAuth: "oauth_token",
		},
		{
			name:       "label lists",
			raw:        customProject,
			m:          baseMigration,
			wantPrefix: customProject,
			want:       project.Runners{Agent: project.Runner{RunsOn: []string{"self-hosted", "arm64"}}, Sync: project.Runner{RunsOn: []string{"self-hosted"}}},
			wantAuth:   "oauth_token",
		},
		{
			name:       "a file without a final newline",
			raw:        strings.TrimSuffix(customProject, "\n"),
			m:          baseMigration,
			wantPrefix: strings.TrimSuffix(customProject, "\n"),
			want:       project.Runners{Agent: project.Runner{RunsOn: []string{"self-hosted", "arm64"}}, Sync: project.Runner{RunsOn: []string{"self-hosted"}}},
			wantAuth:   "oauth_token",
		},
		{
			name:       "an empty claude block gets the auth under it",
			raw:        customProject + "claude:  # how agents reach Claude\n",
			m:          Migration{ClaudeAuth: "oauth_token"},
			wantPrefix: customProject + "claude:  # how agents reach Claude\n",
			wantAuth:   "oauth_token",
		},
		{
			name:       "runners already set are not touched, even when the key is empty",
			raw:        customProject + "runners: {}\n",
			m:          Migration{ClaudeAuth: "oauth_token", AgentRunsOn: []string{"x"}},
			runnersSet: true,
			wantPrefix: customProject + "runners: {}\n",
			wantAuth:   "oauth_token",
		},
		{
			name:       "an auth the file has is kept",
			raw:        customProject + "claude:\n  auth: api_key\n",
			m:          Migration{ClaudeAuth: "api_key"},
			runnersSet: true,
			wantPrefix: customProject + "claude:\n  auth: api_key\n",
			wantAuth:   "api_key",
		},
		{
			name:    "a claude key that is not a block is refused",
			raw:     customProject + "claude: {}\n",
			m:       Migration{ClaudeAuth: "oauth_token"},
			wantErr: "set it to oauth_token by hand",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cur, err := project.Decode([]byte(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			got, err := withMigration(tc.raw, cur, tc.m, tc.runnersSet)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(got, tc.wantPrefix) {
				t.Errorf("the file must keep what it had:\n%s", got)
			}
			dec, err := project.Decode([]byte(got))
			if err != nil {
				t.Fatalf("%v\n%s", err, got)
			}
			if !reflect.DeepEqual(dec.Runners, tc.want) || dec.Claude.Auth != tc.wantAuth {
				t.Errorf("runners %+v, auth %q; want %+v, %q\n%s", dec.Runners, dec.Claude.Auth, tc.want, tc.wantAuth, got)
			}
			if !reflect.DeepEqual(dec.Enabled, cur.Enabled) || !reflect.DeepEqual(dec.Checks, cur.Checks) {
				t.Error("the other settings must not change")
			}
		})
	}
}

func TestHasRunners(t *testing.T) {
	withRunners, _ := project.Decode([]byte(customProject + "runners:\n  agent:\n    runs_on: x\n"))
	tests := []struct {
		name string
		raw  string
		cur  project.Config
		want bool
	}{
		{"none", customProject, project.Config{}, false},
		{"set", "", withRunners, true},
		{"the key, empty", customProject + "runners: {}\n", project.Config{}, true},
		{"a comment is not the key", customProject + "# runners:\n", project.Config{}, false},
	}
	for _, tc := range tests {
		if got := HasRunners(tc.raw, tc.cur); got != tc.want {
			t.Errorf("%s: HasRunners = %v, want %v", tc.name, got, tc.want)
		}
	}
}
