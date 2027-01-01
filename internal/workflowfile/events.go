package workflowfile

import (
	"fmt"
	"slices"

	"gopkg.in/yaml.v3"
)

// EventWorkflowRun is the event that the end of another workflow raises.
const EventWorkflowRun = "workflow_run"

// defaultPullTypes are the activity types that a pull request event without `types` listens to. Any other
// event without `types` listens to all of its own.
var defaultPullTypes = []string{"opened", eventSynchronize, "reopened"}

// Event is an event that a workflow file listens to.
type Event struct {
	// Workflows are the names of the `workflows` filter, as written; only EventWorkflowRun has one.
	Workflows []string
	// Types are the activity types as written; Listens reads them, and knows those of an event without any.
	Types []string

	name string
}

// Events reads the events that a workflow file listens to, by name. A file, its `on` key, or the types of
// an event that cannot be read are an error.
func Events(content string) (map[string]Event, error) {
	configs, err := eventConfigs(content)
	if err != nil {
		return nil, err
	}
	events := make(map[string]Event, len(configs))
	for name, config := range configs {
		var f struct {
			Types     patternList `yaml:"types"`
			Workflows patternList `yaml:"workflows"`
		}
		// The configuration of a schedule is a list, which has neither.
		if n := resolve(&config); n.Kind != 0 && n.Kind != yaml.SequenceNode {
			if err := n.Decode(&f); err != nil {
				return nil, fmt.Errorf("the event %s: %w", name, err)
			}
		}
		events[name] = Event{Workflows: f.Workflows, Types: f.Types, name: name}
	}
	return events, nil
}

// Listens tells whether the event starts the workflow for an activity type.
func (e Event) Listens(activity string) Start {
	if len(e.Types) == 0 && (e.name == "pull_request" || e.name == "pull_request_target") && !slices.Contains(defaultPullTypes, activity) {
		return Start{Answer: No}
	}
	return filter(Doubt{Event: e.name, Filter: "types", Patterns: e.Types}, activity)
}
