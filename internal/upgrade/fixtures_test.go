package upgrade

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"text/template"
)

// v013 describes the workflows release v0.13.0 generated for a repository.
type v013 struct {
	// Kind is "gitea" or "github".
	Kind string
	// Tag is the image tag, for example v0.13.0 or v0.13.0-go.
	Tag string
	// AgentRunsOn and SyncRunsOn are written after `runs-on: ` as they are: a label or a flow list.
	AgentRunsOn, SyncRunsOn string
}

// workflows renders agents.yaml and harness.yaml from the templates of v0.13.0, kept unchanged in
// testdata/v0.13.0, with the data onboard.render gave them.
func (w v013) workflows(t *testing.T) (agents, harness string) {
	t.Helper()
	data := map[string]any{
		"Kind":           w.Kind,
		"App":            w.Kind == "github",
		"BaseImage":      RunnerImage + ":" + strings.TrimSuffix(w.Tag, "-go"),
		"AgentImage":     RunnerImage + ":" + w.Tag,
		"RegistryUser":   "ai-bot",
		"RegistrySecret": "HARNESS_REGISTRY_TOKEN",
		"DefaultBranch":  "main",
		"Bot":            "ai-bot",
		"RunsOnAgent":    w.AgentRunsOn,
		"RunsOnSync":     w.SyncRunsOn,
	}
	return renderV013(t, "agents.yaml.tmpl", data), renderV013(t, "harness.yaml.tmpl", data)
}

func renderV013(t *testing.T, name string, data map[string]any) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "v0.13.0", name))
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := template.New(name).Delims("[[", "]]").Parse(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := tpl.Execute(&sb, data); err != nil {
		t.Fatal(err)
	}
	return sb.String()
}
