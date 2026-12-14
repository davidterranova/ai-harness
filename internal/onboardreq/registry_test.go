package onboardreq

import "testing"

const newRegistry = "# Onboarded by `harness onboard` (docs/onboarding.md). One file per onboarded repository.\n" +
	"repository: homelab/x\nonboarded: 2026-12-14\nimage: reg/harness-runner:v0.11.0-go\nworkflows:\n  bug: 1\n  feature: 3\n" +
	"maintainers: [alice]\nallowed_users: [alice, bob]\nonboarding_pull_request: https://git/pulls/9\n"

func TestMergeRegistry(t *testing.T) {
	tests := map[string]struct {
		existing, onboarding, want string
	}{
		"no existing file": {
			existing: "", onboarding: newRegistry, want: newRegistry,
		},
		"comment and upgrade_pull_request stay in place (AC-52)": {
			existing:   "# my note\nrepository: homelab/x\nonboarded: 2026-01-05\nimage: reg/harness-runner:v0.10.0\nworkflows:\n  feature: 3\nmaintainers: [alice]\nallowed_users: [alice, bob]\nupgrade_pull_request: https://git/pulls/4\n# tail\n",
			onboarding: newRegistry,
			want: "# my note\nrepository: homelab/x\nonboarded: 2026-01-05\nimage: reg/harness-runner:v0.11.0-go\nworkflows:\n  bug: 1\n  feature: 3\nmaintainers: [alice]\nallowed_users: [alice, bob]\nupgrade_pull_request: https://git/pulls/4\n# tail\n" +
				"onboarding_pull_request: https://git/pulls/9\n",
		},
		"an older image is replaced (AC-53)": {
			existing:   "repository: homelab/x\nonboarded: 2026-01-05\nimage: reg/harness-runner:v0.10.0\nworkflows:\n  feature: 3\nmaintainers: [alice]\nallowed_users: [alice, bob]\nonboarding_pull_request: https://git/pulls/9\n",
			onboarding: newRegistry,
			want:       "repository: homelab/x\nonboarded: 2026-01-05\nimage: reg/harness-runner:v0.11.0-go\nworkflows:\n  bug: 1\n  feature: 3\nmaintainers: [alice]\nallowed_users: [alice, bob]\nonboarding_pull_request: https://git/pulls/9\n",
		},
		"the workflows block is replaced whole (AC-54)": {
			existing:   "repository: homelab/x\nonboarded: 2026-01-05\nworkflows:\n  feature: 2\n  review: 1\nimage: old\nmaintainers: [alice]\nallowed_users: [alice, bob]\nonboarding_pull_request: https://git/pulls/9\n",
			onboarding: newRegistry,
			want:       "repository: homelab/x\nonboarded: 2026-01-05\nworkflows:\n  bug: 1\n  feature: 3\nimage: reg/harness-runner:v0.11.0-go\nmaintainers: [alice]\nallowed_users: [alice, bob]\nonboarding_pull_request: https://git/pulls/9\n",
		},
		"a missing key is appended at the end (AC-55, EC-19)": {
			existing:   "# note\nrepository: homelab/x\nimage: old\nworkflows:\n  feature: 3\nupgrade_pull_request: https://git/pulls/4\n",
			onboarding: newRegistry,
			want: "# note\nrepository: homelab/x\nimage: reg/harness-runner:v0.11.0-go\nworkflows:\n  bug: 1\n  feature: 3\nupgrade_pull_request: https://git/pulls/4\n" +
				"onboarded: 2026-12-14\nmaintainers: [alice]\nallowed_users: [alice, bob]\nonboarding_pull_request: https://git/pulls/9\n",
		},
		"onboarded keeps its date (AC-56)": {
			existing:   "repository: homelab/x\nonboarded: 2026-01-05\n",
			onboarding: newRegistry,
			want: "repository: homelab/x\nonboarded: 2026-01-05\n" +
				"image: reg/harness-runner:v0.11.0-go\nworkflows:\n  bug: 1\n  feature: 3\nmaintainers: [alice]\nallowed_users: [alice, bob]\nonboarding_pull_request: https://git/pulls/9\n",
		},
		"an onboarding without a pull request keeps the line (AC-57, EC-20)": {
			existing:   "repository: homelab/x\nonboarded: 2026-01-05\nimage: reg/harness-runner:v0.11.0-go\nworkflows:\n  bug: 1\n  feature: 3\nmaintainers: [alice]\nallowed_users: [alice, bob]\nonboarding_pull_request: https://git/pulls/9\n",
			onboarding: "# Onboarded by x\nrepository: homelab/x\nonboarded: 2026-12-14\nimage: reg/harness-runner:v0.11.0-go\nworkflows:\n  bug: 1\n  feature: 3\nmaintainers: [alice]\nallowed_users: [alice, bob]\n",
			want:       "repository: homelab/x\nonboarded: 2026-01-05\nimage: reg/harness-runner:v0.11.0-go\nworkflows:\n  bug: 1\n  feature: 3\nmaintainers: [alice]\nallowed_users: [alice, bob]\nonboarding_pull_request: https://git/pulls/9\n",
		},
		"a file without a final newline": {
			existing:   "repository: homelab/x\nonboarded: 2026-01-05\nimage: old",
			onboarding: "repository: homelab/x\nonboarded: 2026-12-14\nimage: new\n",
			want:       "repository: homelab/x\nonboarded: 2026-01-05\nimage: new\n",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := MergeRegistry(tc.existing, tc.onboarding)
			if got != tc.want {
				t.Errorf("MergeRegistry =\n%s\nwant\n%s", got, tc.want)
			}
			if again := MergeRegistry(got, tc.onboarding); again != got {
				t.Errorf("a second merge changed the file:\n%s", again)
			}
		})
	}
}
