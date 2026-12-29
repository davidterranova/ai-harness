package dispatch

import (
	"fmt"
	"path"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// The designer's own check of its mock-ups (#665): it renders each page into agent.PicturesDir, looks at
// the pictures and fixes the page before it asks or reports. The engine never reads what is there: it
// renders the pictures it publishes itself (preview.go).

// checksPictures reports whether agent a checks the pictures of its mock-ups: it designs the interface,
// in a repository with a mock-up store and a render command.
func (s *Service) checksPictures(a agent.Agent) bool {
	return a.CanUX && s.Mocks != nil && s.States != nil && s.States.Project.MocksRender != ""
}

// makePictures makes the directory of the pictures before a call of agent a, when a checks them. A
// failure never stops the run: the designer then names its mock-ups as unchecked.
func (s *Service) makePictures(issue int64, a agent.Agent) {
	if !s.checksPictures(a) {
		return
	}
	if err := agent.MakePicturesDir(s.Dir); err != nil {
		s.Log.Warn("no directory for the designer's pictures", "issue", issue, "agent", a.Name, "error", err)
	}
}

// removePictures removes the directory of the pictures at the end of a run of agent a, when a checks
// them. It takes no context, so a stopped run is cleaned too.
func (s *Service) removePictures(issue int64, a agent.Agent) {
	if !s.checksPictures(a) {
		return
	}
	if err := agent.RemovePicturesDir(s.Dir); err != nil {
		s.Log.Warn("the designer's pictures were not removed", "issue", issue, "agent", a.Name, "error", err)
	}
}

// pictureName is the file name of the picture of the mock-up name at width.
func pictureName(name string, width int) string { return fmt.Sprintf("%s-%d.png", name, width) }

// renderCommand is the call of the repository's command render (mocks.render) for the mock-up name at
// width, its page and its picture in dir, relative to the root of the checkout, where it runs.
func renderCommand(render, dir, name string, width int) string {
	return fmt.Sprintf("%s %s %s %d", render, path.Join(dir, name+".html"), path.Join(dir, pictureName(name, width)), width)
}

// mockupTask is what the designer's task says about mock-ups: nothing without a store, mockupRules with
// one, and the check of the pictures after them where the repository can render.
func (r *stateRun) mockupTask() string {
	switch {
	case r.s.Mocks == nil:
		return ""
	case !r.s.checksPictures(r.agent):
		return mockupRules
	}
	return mockupRules + pictureRules(r.s.States.Project.MocksRender)
}

// pictureRules is the check of the pictures in the designer's task, with the render command render.
func pictureRules(render string) string {
	var widths, commands []string
	for _, w := range mockupWidths {
		widths = append(widths, fmt.Sprint(w))
		commands = append(commands, renderCommand(render, agent.PicturesDir, "<name>", w))
	}
	return fmt.Sprintf(`
### Check the pictures of your mock-ups

The engine renders each mock-up at %[1]s px and shows these pictures to the person. Before you ask a question with mock-ups or report, check each mock-up at both widths:

1. From Bash, write the page to `+"`%[2]s/<name>.html`"+`. The engine makes this directory, at the root of the checkout, and removes it when the run ends.
2. Render it at both widths, from the root of the checkout, with paths relative to it:

`+"```"+`
%[3]s
`+"```"+`

3. Open each picture with `+"`Read`"+` and look for what is wrong: text cut off or overlapping, elements out of the page, an option or a letter missing.
4. Fix the page, render it again and look again. The page after its `+"`MOCKUP:`"+` line must be the one you last checked.

Save turns: render several pages in one Bash command, and open several pictures in one message. When you are called again, the directory may be empty: write a page there again only if you change it.

Keep enough turns and time, as given in "Limits of this run", for your question or report. When they get short, stop checking and deliver.

A mock-up whose pictures you could not check (the command fails, writes no picture, or the picture does not open), or that still has a fault, is delivered all the same. Name each one, with the cause:

- in a report, in one `+"`⚠️`"+` line of the `+"`TLDR:`"+` block;
- in a question, in its text after `+"`NEEDS_INPUT:`"+`, before the first `+"`MOCKUP:`"+` line.

When pictures could not be checked, also give the cause in one line `+"`PROBLEM: <cause>`"+` for the whole run, at the start of a line, outside any code block, before `+"`INTERFACE:` or `NEEDS_INPUT:`"+`.
`, strings.Join(widths, " and "), agent.PicturesDir, strings.Join(commands, "\n"))
}

// warningLines are the ⚠️ lines of a TLDR. A short report comment does not show its TLDR (foldReport),
// and these lines name the mock-ups nobody checked, which the person must read there.
func warningLines(tldr string) string {
	var out []string
	for _, line := range strings.Split(tldr, "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, " \t-*"), "⚠") { // with or without its variation selector
			out = append(out, strings.TrimSpace(line))
		}
	}
	return strings.Join(out, "\n")
}
