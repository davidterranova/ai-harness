package upgrade

import (
	"bytes"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

var (
	runnersKey      = regexp.MustCompile(`(?m)^runners:`)
	claudeKey       = regexp.MustCompile(`(?m)^claude:`)
	emptyClaudeLine = regexp.MustCompile(`(?m)^claude:[ \t]*(#.*)?$`)
)

// HasRunners reports whether project.yaml already says where the jobs run. The key counts even
// when it is empty, so that a second one is never added.
func HasRunners(raw string, cur project.Config) bool {
	return runnersKey.MatchString(raw) || !reflect.DeepEqual(cur.Runners, project.Runners{})
}

// withMigration returns the text of project.yaml with the migration added: a runners block when
// the migration has runners, and claude.auth when the file has none. The file is edited as text,
// by appending, so that its comments, its order and its other settings stay as they are; it is
// never rendered again from the configuration. The result is decoded to check it says what the
// migration says.
func withMigration(raw string, cur project.Config, m Migration, runnersSet bool) (string, error) {
	out := raw
	runners := project.Runners{
		Agent: project.Runner{RunsOn: m.AgentRunsOn, Container: m.AgentContainer, Setup: m.AgentSetup},
		Sync:  project.Runner{RunsOn: m.SyncRunsOn},
	}
	wantRunners := !runnersSet && !reflect.DeepEqual(runners, project.Runners{})
	if wantRunners {
		block, err := runnersBlock(runners)
		if err != nil {
			return "", err
		}
		out = appendBlock(out, "# Where the harness jobs run, moved from the workflows of the runner image by `harness upgrade`.\n"+block)
	}
	if cur.Claude.Auth == "" {
		var err error
		if out, err = withClaudeAuth(out, m.ClaudeAuth); err != nil {
			return "", err
		}
	}

	got, err := project.Decode([]byte(out))
	if err != nil {
		return "", fmt.Errorf("%s after the migration: %w", ProjectFile, err)
	}
	if wantRunners && !reflect.DeepEqual(got.Runners, runners) {
		return "", fmt.Errorf("%s: cannot add the runners by editing the file: add runners by hand (see docs/onboarding.md)", ProjectFile)
	}
	if got.Claude.Auth != m.ClaudeAuth {
		return "", fmt.Errorf("%s: cannot set claude.auth by editing the file: set it to %s by hand", ProjectFile, m.ClaudeAuth)
	}
	return out, nil
}

// withClaudeAuth adds claude.auth: under an existing empty `claude:` line, or as a new block.
func withClaudeAuth(raw, auth string) (string, error) {
	switch {
	case emptyClaudeLine.MatchString(raw):
		loc := emptyClaudeLine.FindStringIndex(raw)
		return raw[:loc[1]] + "\n  auth: " + auth + raw[loc[1]:], nil
	case claudeKey.MatchString(raw):
		return "", fmt.Errorf("%s: cannot add claude.auth by editing the file (claude is not a block): set it to %s by hand", ProjectFile, auth)
	}
	return appendBlock(raw, "claude:\n  auth: "+auth+"\n"), nil
}

// appendBlock adds a block of top-level keys at the end, after a blank line.
func appendBlock(raw, block string) string {
	if raw != "" && !strings.HasSuffix(raw, "\n") {
		raw += "\n"
	}
	if raw != "" && !strings.HasSuffix(raw, "\n\n") {
		raw += "\n"
	}
	return raw + block
}

type runnerDoc struct {
	RunsOn    any      `yaml:"runs_on,omitempty"` // a label, or a list of them
	Container string   `yaml:"container,omitempty"`
	Setup     []string `yaml:"setup,omitempty"`
}

func newRunnerDoc(r project.Runner) *runnerDoc {
	if len(r.RunsOn) == 0 && r.Container == "" && len(r.Setup) == 0 {
		return nil
	}
	d := &runnerDoc{Container: r.Container, Setup: r.Setup}
	switch len(r.RunsOn) {
	case 0:
	case 1:
		d.RunsOn = r.RunsOn[0]
	default:
		d.RunsOn = r.RunsOn
	}
	return d
}

// runnersBlock is the runners key of project.yaml for the runners given.
func runnersBlock(r project.Runners) (string, error) {
	doc := struct {
		Runners struct {
			Agent *runnerDoc `yaml:"agent,omitempty"`
			Sync  *runnerDoc `yaml:"sync,omitempty"`
		} `yaml:"runners"`
	}{}
	doc.Runners.Agent, doc.Runners.Sync = newRunnerDoc(r.Agent), newRunnerDoc(r.Sync)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return "", fmt.Errorf("write the runners of %s: %w", ProjectFile, err)
	}
	return buf.String(), nil
}
