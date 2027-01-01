// Package workflowfile reads the content of one workflow file of an Actions platform: its name, its
// triggers and its jobs. Each reader stands alone, so that a section that cannot be read does not hide
// the others. It is the one home of these rules, for the engine and for `harness advise` (#800).
package workflowfile

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// Name is the `name:` of a workflow file as written, empty when it has none. A name that is not a plain
// value is an error, as is a file that is not valid YAML.
func Name(content string) (string, error) {
	var file struct {
		Name yaml.Node `yaml:"name"`
	}
	if err := yaml.Unmarshal([]byte(content), &file); err != nil {
		return "", err
	}
	n := resolve(&file.Name)
	switch {
	case n.Kind == 0, n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null":
		return "", nil
	case n.Kind != yaml.ScalarNode:
		return "", fmt.Errorf("line %d: the `name` key is not a string", n.Line)
	}
	return n.Value, nil
}

// resolve returns the node an alias stands for, and any other node as it is.
func resolve(n *yaml.Node) *yaml.Node {
	for n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}
