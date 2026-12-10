package workflow

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strconv"

	"gopkg.in/yaml.v3"
)

// Catalog holds every published workflow version (D10).
type Catalog struct {
	byRef map[Ref]Workflow
}

// NewCatalog builds a catalog from workflows, rejecting duplicates and invalid ones.
func NewCatalog(workflows ...Workflow) (Catalog, error) {
	c := Catalog{byRef: map[Ref]Workflow{}}
	var errs []error
	for _, w := range workflows {
		if err := w.Validate(); err != nil {
			errs = append(errs, err)
			continue
		}
		if _, dup := c.byRef[w.Ref()]; dup {
			errs = append(errs, fmt.Errorf("workflow %s: defined twice", w.Ref()))
			continue
		}
		c.byRef[w.Ref()] = w
	}
	return c, errors.Join(errs...)
}

// Get returns one workflow version.
func (c Catalog) Get(ref Ref) (Workflow, bool) {
	w, ok := c.byRef[ref]
	return w, ok
}

// Versions returns every version of a workflow name, oldest first.
func (c Catalog) Versions(name string) []Workflow {
	var out []Workflow
	for ref, w := range c.byRef {
		if ref.Name == name {
			out = append(out, w)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out
}

// All returns every workflow version, sorted by name then version.
func (c Catalog) All() []Workflow {
	out := make([]Workflow, 0, len(c.byRef))
	for _, w := range c.byRef {
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Version < out[j].Version
	})
	return out
}

var filePattern = regexp.MustCompile(`^([a-z][a-z0-9-]*)/v([1-9][0-9]*)\.yaml$`)

// LoadCatalog reads every <name>/v<N>.yaml file under the root of fsys. The name and version inside
// a file must match its path.
func LoadCatalog(fsys fs.FS) (Catalog, error) {
	var (
		workflows []Workflow
		errs      []error
	)
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || path.Ext(p) != ".yaml" {
			return nil
		}
		m := filePattern.FindStringSubmatch(p)
		if m == nil {
			errs = append(errs, fmt.Errorf("%s: workflow files must be named <name>/v<N>.yaml", p))
			return nil
		}
		raw, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		w, err := Decode(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p, err))
			return nil
		}
		if version, _ := strconv.Atoi(m[2]); w.Name != m[1] || w.Version != version {
			errs = append(errs, fmt.Errorf("%s: declares %s, path says %s@%s", p, w.Ref(), m[1], m[2]))
			return nil
		}
		workflows = append(workflows, w)
		return nil
	})
	if err != nil {
		return Catalog{}, err
	}
	c, err := NewCatalog(workflows...)
	return c, errors.Join(append(errs, err)...)
}

// fileModel is the YAML shape of a workflow file. It stays private so the domain type carries no
// encoding tags.
type fileModel struct {
	Name        string `yaml:"name"`
	Version     int    `yaml:"version"`
	Board       string `yaml:"board"`
	ClosedState string `yaml:"closed_state"`
	SplitState  string `yaml:"split_state"`
	States      []struct {
		ID      string    `yaml:"id"`
		Label   string    `yaml:"label"`
		Column  string    `yaml:"column"`
		OnEnter *hookFile `yaml:"on_enter"`
	} `yaml:"states"`
	Transitions []struct {
		From string    `yaml:"from"`
		To   string    `yaml:"to"`
		By   oneOrMany `yaml:"by"`
	} `yaml:"transitions"`
}

// hookFile accepts `on_enter: implementer` as well as
// `on_enter: { agent: implementer, prompt: prompts/reproduce.md, model: strong }`.
type hookFile struct {
	Agent  string `yaml:"agent"`
	Prompt string `yaml:"prompt"`
	Model  string `yaml:"model"`
}

func (h *hookFile) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		h.Agent = n.Value
		return nil
	}
	type plain hookFile
	var p plain
	if err := n.Decode(&p); err != nil {
		return err
	}
	*h = hookFile(p)
	return nil
}

// oneOrMany accepts `by: human` as well as `by: [human, agent:reviewer]`.
type oneOrMany []string

func (o *oneOrMany) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*o = []string{n.Value}
		return nil
	}
	var many []string
	if err := n.Decode(&many); err != nil {
		return err
	}
	*o = many
	return nil
}

// Decode parses one workflow file. Unknown fields are rejected so a typo cannot pass unnoticed.
func Decode(raw []byte) (Workflow, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var m fileModel
	if err := dec.Decode(&m); err != nil {
		return Workflow{}, fmt.Errorf("decode: %w", err)
	}
	w := Workflow{Name: m.Name, Version: m.Version, Board: m.Board, ClosedState: m.ClosedState, SplitState: m.SplitState}
	for _, s := range m.States {
		st := State{ID: s.ID, Label: s.Label, Column: s.Column}
		if s.OnEnter != nil {
			st.OnEnter = &Hook{Agent: s.OnEnter.Agent, Prompt: s.OnEnter.Prompt, Model: s.OnEnter.Model}
		}
		w.States = append(w.States, st)
	}
	for _, t := range m.Transitions {
		w.Transitions = append(w.Transitions, Transition{From: t.From, To: t.To, By: t.By})
	}
	return w, nil
}
