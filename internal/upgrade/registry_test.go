package upgrade

import (
	"strings"
	"testing"
)

func TestUpdateRegistry(t *testing.T) {
	existing := `# Onboarded by ` + "`harness onboard`" + `
repository: homelab/cqrs
onboarded: 2026-12-08
image: x/harness-runner:v0.9.0-go   # upgraded by homelab/cqrs#14
workflows:
  feature: 3
  bug: 1
maintainers: [davidterranova]
allowed_users: [davidterranova]
onboarding_pull_request: https://git/pulls/1
`
	got := UpdateRegistry(existing, "x/harness-runner:v0.10.0-go", map[string]int{"feature": 4, "bug": 1}, "https://git/pulls/2")
	want := `# Onboarded by ` + "`harness onboard`" + `
repository: homelab/cqrs
onboarded: 2026-12-08
image: x/harness-runner:v0.10.0-go
workflows:
  bug: 1
  feature: 4
maintainers: [davidterranova]
allowed_users: [davidterranova]
onboarding_pull_request: https://git/pulls/1
upgrade_pull_request: https://git/pulls/2
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	// A second upgrade replaces the link instead of adding another.
	again := UpdateRegistry(got, "x/harness-runner:v0.11.0-go", map[string]int{"feature": 4, "bug": 1}, "https://git/pulls/3")
	if strings.Count(again, "upgrade_pull_request:") != 1 || !strings.Contains(again, "upgrade_pull_request: https://git/pulls/3\n") {
		t.Errorf("second update:\n%s", again)
	}
}

func TestNewRegistry(t *testing.T) {
	got := NewRegistry("homelab/cqrs", "x/harness-runner:v0.10.0", map[string]int{"feature": 4}, "https://git/pulls/2")
	for _, s := range []string{"repository: homelab/cqrs\n", "image: x/harness-runner:v0.10.0\n", "workflows:\n  feature: 4\n", "upgrade_pull_request: https://git/pulls/2\n"} {
		if !strings.Contains(got, s) {
			t.Errorf("registry misses %q:\n%s", s, got)
		}
	}
}
