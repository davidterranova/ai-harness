package advise

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// ProjectFile is the repository's own configuration.
const ProjectFile = ".ai-harness/project.yaml"

// setup is what the checks judge.
type setup struct {
	in Input
	// project is project.yaml as this release reads it. When projectDoubt is not empty, it could not be
	// read, or this release refuses it, and project is empty.
	project      project.Config
	projectDoubt string
	// workflows are the workflow files that the platform uses.
	workflows workflowSet
}

// readSetup reads the setup. A project.yaml that is missing, and not declared as unreadable, is an
// error: there is no setup to judge.
func readSetup(fsys fs.FS, in Input) (setup, error) {
	s := setup{in: in}
	f := readFile(fsys, in.Unreadable, ProjectFile)
	if f.missing {
		return setup{}, fmt.Errorf("%s is missing: the repository is not onboarded, or, if the file could not be read, declare it with --%s %s", ProjectFile, FlagUnreadable, ProjectFile)
	}
	s.workflows = readWorkflows(fsys, in)
	if f.doubt != "" {
		s.projectDoubt = f.doubt
		return s, nil
	}
	cfg, err := decodeProject(f.content)
	if err != nil {
		s.projectDoubt = fmt.Sprintf("this release refuses %s: %s", ProjectFile, printable(oneLine(err.Error())))
		return s, nil
	}
	s.project = cfg
	return s, nil
}

// decodeProject reads project.yaml without the workflow catalog, which no check needs (TD-8 of #800).
func decodeProject(raw []byte) (project.Config, error) {
	cfg, err := project.Decode(raw)
	if err != nil {
		return project.Config{}, err
	}
	if err := cfg.Runners.Validate(); err != nil {
		return project.Config{}, err
	}
	return cfg, nil
}

// file is a path of the setup, in one of three states: missing, unreadable (doubt says why), or read.
type file struct {
	content []byte
	missing bool
	doubt   string
}

// readFile reads a path of the setup. A declared path is unreadable whatever is on the disk, and only a
// path that does not exist is missing: any other failure leaves a doubt, never an absence.
func readFile(fsys fs.FS, unreadable []string, name string) file {
	if declared(unreadable, name) {
		return file{doubt: declaredDoubt(name)}
	}
	info, err := fs.Stat(fsys, name)
	if err == nil && !info.Mode().IsRegular() {
		return file{doubt: printable(name) + " is not a regular file"}
	}
	var content []byte
	if err == nil {
		content, err = fs.ReadFile(fsys, name)
	}
	switch {
	case err == nil:
		return file{content: content}
	case errors.Is(err, fs.ErrNotExist) && !brokenLink(fsys, name):
		return file{missing: true}
	}
	return file{doubt: readDoubt(name, err)}
}

// declaredDoubt is the doubt about a path that the caller declared.
func declaredDoubt(name string) string {
	return fmt.Sprintf("%s was declared with --%s", printable(name), FlagUnreadable)
}

// readDoubt is the doubt about a path whose read failed.
func readDoubt(name string, err error) string {
	return fmt.Sprintf("%s could not be read: %s", printable(name), printable(err.Error()))
}

// brokenLink tells whether name is not found because of a symbolic link that leads nowhere, at name or
// at a directory above it: the repository has that entry, so the file is not known to be missing.
func brokenLink(fsys fs.FS, name string) bool {
	for p := name; p != "."; p = path.Dir(p) {
		if _, err := fs.Lstat(fsys, p); err == nil {
			_, err = fs.Stat(fsys, p)
			return err != nil
		}
	}
	return false
}

// declared tells whether name is one of the paths, or lies under one; "." covers everything.
func declared(paths []string, name string) bool {
	for _, p := range paths {
		if p == "." || name == p || strings.HasPrefix(name, p+"/") {
			return true
		}
	}
	return false
}

// oneLine puts the lines of an error on one.
func oneLine(s string) string {
	var b strings.Builder
	for line := range strings.Lines(s) {
		if b.Len() > 0 {
			if strings.HasSuffix(b.String(), ":") {
				b.WriteString(" ")
			} else {
				b.WriteString("; ")
			}
		}
		b.WriteString(strings.TrimSpace(line))
	}
	return b.String()
}

// printable quotes a value taken from a file when it holds a character that is not printable, so that it
// cannot send control codes to a terminal.
func printable(s string) string {
	if !utf8.ValidString(s) || strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return strconv.Quote(s)
	}
	return s
}
