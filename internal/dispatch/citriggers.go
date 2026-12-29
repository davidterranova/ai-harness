package dispatch

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"gopkg.in/yaml.v3"
)

// Which workflow files the platform starts for a push to a pull request (#694, TD-5 of #688): it tells a
// head with no CI at all from one whose CI has not reported yet. A doubt always counts as "it starts": a
// wrong yes leaves a merge to a person, a wrong no would merge untested code.

// eventSynchronize is the type of a pull request event that a push to its head branch raises.
const eventSynchronize = "synchronize"

// eventFilters are the filters of an event that decide whether it starts a workflow. Path filters are
// ignored (FR-6).
type eventFilters struct {
	Types          patternList `yaml:"types"`
	Branches       patternList `yaml:"branches"`
	BranchesIgnore patternList `yaml:"branches-ignore"`
	Tags           patternList `yaml:"tags"`
	TagsIgnore     patternList `yaml:"tags-ignore"`
}

// patternList is a filter's value: a list, or a single pattern.
type patternList []string

func (p *patternList) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*p = patternList{n.Value}
		return nil
	}
	return n.Decode((*[]string)(p))
}

// startsForPull tells whether the platform would start the workflow for a push to a pull request from
// branch head into branch base. A file, or an `on` key, that cannot be read is an error (EC-5).
func startsForPull(w forge.WorkflowFile, head, base string) (bool, error) {
	events, err := workflowEvents(w.Content)
	if err != nil {
		return false, fmt.Errorf("read the triggers of the workflow %s: %w", w.Name, err)
	}
	for name, f := range events {
		switch name {
		case "push":
			tagsOnly := len(f.Branches)+len(f.BranchesIgnore) == 0 && len(f.Tags)+len(f.TagsIgnore) > 0
			if !tagsOnly && f.mayRunOn(head) {
				return true, nil
			}
		case "pull_request", "pull_request_target":
			if (len(f.Types) == 0 || selects(f.Types, eventSynchronize, true)) && f.mayRunOn(base) {
				return true, nil
			}
		}
	}
	return false, nil
}

// workflowEvents reads the `on` key of a workflow file: one event, a list of events, or a map of events
// to their filters. The filters are read for the events startsForPull looks at only.
func workflowEvents(content string) (map[string]eventFilters, error) {
	var file struct {
		On yaml.Node `yaml:"on"`
	}
	if err := yaml.Unmarshal([]byte(content), &file); err != nil {
		return nil, err
	}
	on := &file.On
	for on.Kind == yaml.AliasNode {
		on = on.Alias
	}
	events := map[string]eventFilters{}
	switch {
	case on.Kind == yaml.ScalarNode && on.ShortTag() == "!!str":
		events[on.Value] = eventFilters{}
	case on.Kind == yaml.SequenceNode:
		var names []string
		if err := on.Decode(&names); err != nil {
			return nil, fmt.Errorf("the `on` key: %w", err)
		}
		for _, n := range names {
			events[n] = eventFilters{}
		}
	case on.Kind == yaml.MappingNode:
		var configs map[string]yaml.Node
		if err := on.Decode(&configs); err != nil {
			return nil, fmt.Errorf("the `on` key: %w", err)
		}
		for name, config := range configs {
			var f eventFilters
			if name == "push" || name == "pull_request" || name == "pull_request_target" {
				if err := config.Decode(&f); err != nil {
					return nil, fmt.Errorf("the event %s: %w", name, err)
				}
			}
			events[name] = f
		}
	default:
		return nil, errors.New("it has no `on` key that names an event")
	}
	return events, nil
}

// mayRunOn tells whether the branch filters let the event run on the branch, true unless they certainly
// exclude it.
func (f eventFilters) mayRunOn(branch string) bool {
	if len(f.Branches) > 0 && !selects(f.Branches, branch, true) {
		return false
	}
	return !selects(f.BranchesIgnore, branch, false)
}

// selects tells whether a list of patterns selects the name: the last pattern that matches decides, and
// one that starts with `!` leaves the name out. doubt is the answer a pattern the engine cannot evaluate
// leans to, and so does a list of `!` patterns alone, which the platforms do not define.
func selects(patterns []string, name string, doubt bool) bool {
	selected := doubt
	for _, p := range patterns {
		if !strings.HasPrefix(p, "!") {
			selected = false
			break
		}
	}
	for _, p := range patterns {
		p, negated := strings.CutPrefix(p, "!")
		matched, known := matchPattern(p, name)
		if known && matched || !known && negated != doubt {
			selected = !negated
		}
	}
	return selected
}

// matchPattern matches a name against a filter pattern made of plain characters, `*` (no slash) and `**`.
// known is false for any other special character, and for `**/`, which may match no directory at all.
func matchPattern(pattern, name string) (matched, known bool) {
	if strings.ContainsAny(pattern, `?+[]{}\`) || strings.Contains(pattern, "**/") {
		return false, false
	}
	re := regexp.QuoteMeta(pattern)
	re = strings.ReplaceAll(re, `\*\*`, `.*`)
	re = strings.ReplaceAll(re, `\*`, `[^/]*`)
	matched, err := regexp.MatchString(`\A(?:`+re+`)\z`, name)
	return matched, err == nil
}
