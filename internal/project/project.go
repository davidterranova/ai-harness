// Package project reads the per-repository harness configuration, .ai-harness/project.yaml.
package project

import (
	"bytes"
	"errors"
	"fmt"
	"sort"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Config is the configuration of one onboarded repository.
type Config struct {
	// DefaultWorkflow is used when a new ticket names no workflow.
	DefaultWorkflow string
	// Enabled maps each enabled workflow name to the version new tickets are pinned to.
	Enabled map[string]int
	// Checks are the shell commands that must pass before an agent's change is pushed.
	Checks []string
}

// Pin returns the reference a new ticket of the named workflow is pinned to.
func (c Config) Pin(name string) (workflow.Ref, bool) {
	v, ok := c.Enabled[name]
	return workflow.Ref{Name: name, Version: v}, ok
}

// EnabledNames returns the enabled workflow names, sorted.
func (c Config) EnabledNames() []string {
	names := make([]string, 0, len(c.Enabled))
	for n := range c.Enabled {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Validate checks the configuration against the catalog.
func (c Config) Validate(cat workflow.Catalog) error {
	var errs []error
	if len(c.Enabled) == 0 {
		errs = append(errs, errors.New("workflows.enabled: at least one workflow is required"))
	}
	if _, ok := c.Enabled[c.DefaultWorkflow]; !ok {
		errs = append(errs, fmt.Errorf("workflows.default: %q is not enabled", c.DefaultWorkflow))
	}
	for _, name := range c.EnabledNames() {
		ref, _ := c.Pin(name)
		if _, ok := cat.Get(ref); !ok {
			errs = append(errs, fmt.Errorf("workflows.enabled: %s is not in the catalog", ref))
		}
	}
	return errors.Join(errs...)
}

type fileModel struct {
	Workflows struct {
		Default string         `yaml:"default"`
		Enabled map[string]int `yaml:"enabled"`
	} `yaml:"workflows"`
	Checks []string `yaml:"checks"`
}

// Decode parses project.yaml. Unknown fields are rejected.
func Decode(raw []byte) (Config, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var m fileModel
	if err := dec.Decode(&m); err != nil {
		return Config{}, fmt.Errorf("decode project config: %w", err)
	}
	return Config{DefaultWorkflow: m.Workflows.Default, Enabled: m.Workflows.Enabled, Checks: m.Checks}, nil
}
