// Command gen writes skills/refine-ticket/SKILL.md (`make skill`). Run it from the repository root.
package main

import (
	"fmt"
	"os"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/skill"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "skill:", err)
		os.Exit(1)
	}
}

func run() error {
	prompt, err := os.ReadFile(skill.PromptPath)
	if err != nil {
		return err
	}
	steps, err := os.ReadFile(skill.StepsPath)
	if err != nil {
		return err
	}
	out, err := skill.Generate(prompt, steps)
	if err != nil {
		return err
	}
	return os.WriteFile(skill.SkillPath, out, 0o644)
}
