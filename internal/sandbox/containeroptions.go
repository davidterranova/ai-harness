package sandbox

import (
	_ "embed"
	"fmt"
	"strings"
)

// The names of the sets of container-options.
const (
	// Unconfined is the set for a job container on a GitHub-hosted Ubuntu runner (O-9): three
	// unconfined security options, without --privileged.
	Unconfined = "unconfined"
	// Privileged is the set for a job container in a VM with Ubuntu's restrict_userns: ai-harness's own
	// agents job and `make in-image`.
	Privileged = "privileged"
)

// containerOptionsFile is the one file of the agent job's container options (NFR-7): this package
// renders it for the onboarding template, the Makefile reads it by path, and ai-harness's agents.yaml
// copies it.
//
//go:embed container-options
var containerOptionsFile string

// ContainerOptions returns the docker options of the named set of container-options.
func ContainerOptions(name string) (string, error) {
	return parseContainerOptions(containerOptionsFile, name)
}

// parseContainerOptions reads the "<name>: <options>" line of name in src; blank lines and lines
// starting with # are skipped.
func parseContainerOptions(src, name string) (string, error) {
	for _, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if ok && strings.TrimSpace(k) == name {
			if v = strings.TrimSpace(v); v != "" {
				return v, nil
			}
			return "", fmt.Errorf("container options %q are empty", name)
		}
	}
	return "", fmt.Errorf("no container options %q", name)
}
