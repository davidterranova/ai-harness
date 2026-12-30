// Package knowncauses reads, checks and matches the list of known causes of the agents' `PROBLEM:`
// lines (#755), a file of the harness directory. `harness validate` refuses a bad list, and the digest
// groups the lines with it.
package knowncauses

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// File is where the list sits in the harness directory.
const File = "problem-causes.yaml"

// List holds the known causes, in the order of the file, which decides between two that match.
type List struct {
	Causes []Cause
}

// Cause is a known cause of problem lines.
type Cause struct {
	Name string
	// Texts are the identifying texts: a problem text that contains one has this cause.
	Texts []string
	// Fix is the ai-harness ticket or pull request that fixes the cause; 0 when the entry names none.
	Fix int64
}

// Load reads and checks the list of the harness directory. A missing file is an error.
func Load(fsys fs.FS) (List, error) {
	raw, err := fs.ReadFile(fsys, File)
	if err != nil {
		return List{}, fmt.Errorf("read the list of known causes: %w", err)
	}
	l, err := Decode(raw)
	if err != nil {
		return List{}, fmt.Errorf("%s: %w", File, err)
	}
	return l, nil
}

// Match returns the first cause of the list with an identifying text contained in text, whatever the
// case and the spacing of both.
func (l List) Match(text string) (Cause, bool) {
	text = normalise(text)
	for _, c := range l.Causes {
		for _, t := range c.Texts {
			if strings.Contains(text, normalise(t)) {
				return c, true
			}
		}
	}
	return Cause{}, false
}

// normalise is s in lower case, trimmed, with each run of whitespace as one space.
func normalise(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// Decode parses and checks a list, and reports every error at once. It walks the YAML nodes rather
// than decode into a struct, so that each error names the entry it is in.
func Decode(raw []byte) (List, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var doc yaml.Node
	if err := dec.Decode(&doc); errors.Is(err, io.EOF) {
		return List{}, errors.New("the file is empty: want the key causes")
	} else if err != nil {
		return List{}, fmt.Errorf("parse: %w", err)
	}
	if err := dec.Decode(new(yaml.Node)); !errors.Is(err, io.EOF) {
		return List{}, errors.New("parse: want one YAML document")
	}
	top, errs := mapping(doc.Content[0], "causes")
	if top == nil {
		return List{}, errors.Join(errs...)
	}
	causes, ok := top["causes"]
	switch {
	case !ok:
		return List{}, errors.Join(append(errs, errors.New("the key causes is missing"))...)
	case causes.Kind != yaml.SequenceNode:
		return List{}, errors.Join(append(errs, errors.New("causes: want a list of entries"))...)
	}
	var l List
	first := map[string]int{} // normalised name -> position of its first entry
	for i, n := range causes.Content {
		c, entryErrs := entry(n)
		if key := normalise(c.Name); key != "" {
			if at, ok := first[key]; ok {
				entryErrs = append(entryErrs, fmt.Errorf("the name is already used by entry %d", at))
			} else {
				first[key] = i + 1
			}
		}
		where := fmt.Sprintf("entry %d", i+1)
		if c.Name != "" {
			where += fmt.Sprintf(" (%q)", c.Name)
		}
		for _, err := range entryErrs {
			errs = append(errs, fmt.Errorf("%s: %w", where, err))
		}
		l.Causes = append(l.Causes, c)
	}
	if len(errs) > 0 {
		return List{}, errors.Join(errs...)
	}
	return l, nil
}

// entry reads one entry of the list, with every error in it.
func entry(n *yaml.Node) (Cause, []error) {
	keys, errs := mapping(n, "name", "texts", "fix")
	if keys == nil {
		return Cause{}, errs
	}
	var c Cause
	if v, ok := keys["name"]; ok && v.Kind != yaml.ScalarNode {
		errs = append(errs, errors.New("name: want a text"))
	} else if c.Name = scalar(v); normalise(c.Name) == "" {
		c.Name = ""
		errs = append(errs, errors.New("no name"))
	}
	switch v, ok := keys["texts"]; {
	case !ok || v.Tag == "!!null" || (v.Kind == yaml.SequenceNode && len(v.Content) == 0):
		errs = append(errs, errors.New("no identifying text: want at least one under texts"))
	case v.Kind != yaml.SequenceNode:
		errs = append(errs, errors.New("texts: want a list of texts"))
	default:
		for i, t := range v.Content {
			t = resolve(t)
			switch {
			case t.Kind != yaml.ScalarNode:
				errs = append(errs, fmt.Errorf("texts: text %d: want a text", i+1))
			case normalise(scalar(t)) == "":
				errs = append(errs, fmt.Errorf("texts: text %d is empty", i+1))
			default:
				c.Texts = append(c.Texts, t.Value)
			}
		}
	}
	if v, ok := keys["fix"]; ok {
		if v.Tag != "!!int" || v.Decode(&c.Fix) != nil || c.Fix <= 0 {
			errs = append(errs, fmt.Errorf("fix: want the number of a ticket or a pull request, greater than 0, got %q", v.Value))
		}
	}
	return c, errs
}

// mapping returns the values of a YAML mapping by key, with an error for each key that is not one of
// known or that is repeated; nil when n is not a mapping.
func mapping(n *yaml.Node, known ...string) (map[string]*yaml.Node, []error) {
	n = resolve(n)
	if n.Kind != yaml.MappingNode {
		return nil, []error{fmt.Errorf("want a mapping with the keys: %s", strings.Join(known, ", "))}
	}
	var errs []error
	out := map[string]*yaml.Node{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		key := n.Content[i].Value
		if _, ok := out[key]; ok {
			errs = append(errs, fmt.Errorf("the key %q is repeated", key))
			continue
		}
		out[key] = resolve(n.Content[i+1])
		if !slices.Contains(known, key) {
			errs = append(errs, fmt.Errorf("unknown key %q: want one of %s", key, strings.Join(known, ", ")))
		}
	}
	return out, errs
}

// resolve follows a YAML alias to the node it names.
func resolve(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode {
		return n.Alias
	}
	return n
}

// scalar is the text of a scalar node, empty for a missing or null one.
func scalar(n *yaml.Node) string {
	if n == nil || n.Tag == "!!null" {
		return ""
	}
	return n.Value
}
