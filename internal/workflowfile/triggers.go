package workflowfile

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Answer says whether an event starts a workflow.
type Answer int

const (
	// No: it certainly does not.
	No Answer = iota
	// Maybe: a Doubt says what the answer depends on.
	Maybe
	// Yes: it certainly does, path filters aside.
	Yes
)

// Doubt is why an answer is Maybe: a filter of an event.
type Doubt struct {
	// Event and Filter name the filter: push and branches.
	Event, Filter string
	// Patterns is the value of the filter, as written.
	Patterns []string
	// UnknownBase is true when the filter is about the base branch, which the caller does not know, and
	// false when the filter itself cannot be evaluated.
	UnknownBase bool
}

// Start is the answer to "does it start?", with its doubts when it is Maybe.
type Start struct {
	Answer Answer
	Doubts []Doubt
}

// eventSynchronize is the type of a pull request event that a push to its head branch raises.
const eventSynchronize = "synchronize"

// pullEvents are the events that a push to the head of a pull request raises, in the order of the doubts.
var pullEvents = []string{"push", "pull_request", "pull_request_target"}

// eventFilters are the filters of an event that decide whether it starts a workflow. Path filters are
// ignored: which files a push changes is not known here.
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

// StartsForPull tells whether the platform starts the workflow for a push to a pull request from branch
// head into branch base; an empty base is one that is not known. A file, or an `on` key, that cannot be
// read is an error.
func StartsForPull(content, head, base string) (Start, error) {
	events, err := workflowEvents(content)
	if err != nil {
		return Start{}, err
	}
	var out Start
	for _, name := range pullEvents {
		f, ok := events[name]
		if !ok {
			continue
		}
		var s Start
		if name == "push" {
			tagsOnly := len(f.Branches)+len(f.BranchesIgnore) == 0 && len(f.Tags)+len(f.TagsIgnore) > 0
			if tagsOnly {
				continue
			}
			s = f.runsOn(name, head, false)
		} else {
			s = all(filter(Doubt{Event: name, Filter: "types", Patterns: f.Types}, eventSynchronize), f.runsOn(name, base, base == ""))
		}
		if s.Answer == Yes {
			return s, nil
		}
		out.Answer = max(out.Answer, s.Answer)
		out.Doubts = append(out.Doubts, s.Doubts...)
	}
	return out, nil
}

// workflowEvents reads the events of a workflow file with their filters, which are read for pullEvents
// only.
func workflowEvents(content string) (map[string]eventFilters, error) {
	configs, err := eventConfigs(content)
	if err != nil {
		return nil, err
	}
	events := make(map[string]eventFilters, len(configs))
	for name, config := range configs {
		var f eventFilters
		if slices.Contains(pullEvents, name) && config.Kind != 0 {
			if err := config.Decode(&f); err != nil {
				return nil, fmt.Errorf("the event %s: %w", name, err)
			}
		}
		events[name] = f
	}
	return events, nil
}

// eventConfigs reads the `on` key of a workflow file: one event, a list of events, or a map of events to
// their configuration, which is the zero node for an event without any.
func eventConfigs(content string) (map[string]yaml.Node, error) {
	var file struct {
		On yaml.Node `yaml:"on"`
	}
	if err := yaml.Unmarshal([]byte(content), &file); err != nil {
		return nil, err
	}
	on := resolve(&file.On)
	configs := map[string]yaml.Node{}
	switch {
	case on.Kind == yaml.ScalarNode && on.ShortTag() == "!!str":
		configs[on.Value] = yaml.Node{}
	case on.Kind == yaml.SequenceNode:
		var names []string
		if err := on.Decode(&names); err != nil {
			return nil, fmt.Errorf("the `on` key: %w", err)
		}
		for _, n := range names {
			configs[n] = yaml.Node{}
		}
	case on.Kind == yaml.MappingNode:
		if err := on.Decode(&configs); err != nil {
			return nil, fmt.Errorf("the `on` key: %w", err)
		}
	default:
		return nil, errors.New("it has no `on` key that names an event")
	}
	return configs, nil
}

// runsOn tells whether the branch filters let the event run on the branch. When the branch is unknown,
// only a filter that gives one answer for every branch decides.
func (f eventFilters) runsOn(event, branch string, unknown bool) Start {
	only := Doubt{Event: event, Filter: "branches", Patterns: f.Branches, UnknownBase: unknown}
	ignored := Doubt{Event: event, Filter: "branches-ignore", Patterns: f.BranchesIgnore, UnknownBase: unknown}
	s := filter(ignored, branch)
	s.Answer = Yes - s.Answer // a branch that the filter selects is left out
	return all(filter(only, branch), s)
}

// filter tells whether the filter of d selects the name, with d as the doubt. One that is not set selects
// everything when it includes, and nothing when it ignores.
func filter(d Doubt, name string) Start {
	if len(d.Patterns) == 0 {
		if d.Filter == "branches-ignore" {
			return Start{Answer: No}
		}
		return Start{Answer: Yes}
	}
	if d.UnknownBase && !slices.Equal(d.Patterns, []string{"**"}) {
		return Start{Answer: Maybe, Doubts: []Doubt{d}}
	}
	// Two leanings that agree are certain.
	atLeast, atMost := selects(d.Patterns, name, false), selects(d.Patterns, name, true)
	switch {
	case atLeast:
		return Start{Answer: Yes}
	case atMost:
		return Start{Answer: Maybe, Doubts: []Doubt{d}}
	}
	return Start{Answer: No}
}

// all is the answer when both must hold: a certain no wins over a doubt.
func all(a, b Start) Start {
	out := Start{Answer: min(a.Answer, b.Answer)}
	if out.Answer == Maybe {
		out.Doubts = slices.Concat(a.Doubts, b.Doubts)
	}
	return out
}

// selects tells whether a list of patterns selects the name: the last pattern that matches decides, and
// one that starts with `!` leaves the name out. doubt is the answer a pattern the engine cannot evaluate
// leans to, and so does a list of `!` patterns alone, which the platforms do not define. What the list
// selects leaning to false, it selects leaning to true as well.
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
