package upgrade

import (
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Entry is one file of the registry: the repository it names, or why it cannot be read.
type Entry struct {
	// File is the file name in the registry directory.
	File string
	// Repo is "<owner>/<repo>"; empty when Err is set.
	Repo string
	Err  error
}

// ReadRegistry lists the repositories the registry files name, in file-name order. It reads
// leniently: only `repository` is required, unknown fields and comments are ignored. A file that
// cannot be read is an Entry with Err, so that the others are still processed. A missing
// directory is an empty registry.
func ReadRegistry(fsys fs.FS) ([]Entry, error) {
	files, err := fs.Glob(fsys, "*.yaml")
	if err != nil {
		return nil, fmt.Errorf("list the registry: %w", err)
	}
	sort.Strings(files)
	entries := make([]Entry, 0, len(files))
	for _, name := range files {
		e := Entry{File: name}
		e.Repo, e.Err = readRepository(fsys, name)
		entries = append(entries, e)
	}
	return entries, nil
}

func readRepository(fsys fs.FS, name string) (string, error) {
	raw, err := fs.ReadFile(fsys, name)
	if err != nil {
		return "", fmt.Errorf("read: %w", err)
	}
	var doc struct {
		Repository string `yaml:"repository"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return "", fmt.Errorf("parse: %w", err)
	}
	repo := strings.TrimSpace(doc.Repository)
	if repo == "" {
		return "", errors.New("no repository field")
	}
	if strings.Count(repo, "/") != 1 || strings.HasPrefix(repo, "/") || strings.HasSuffix(repo, "/") {
		return "", fmt.Errorf("repository %q is not <owner>/<repo>", repo)
	}
	return repo, nil
}

// Outcome names what a successful upgrade did, in the words of the summary of `--all`.
func (r Report) Outcome() string {
	switch {
	case r.Opened:
		return "pull request opened: " + r.PullURL
	case r.PullURL != "":
		return "pull request already open: " + r.PullURL
	}
	for _, s := range r.Steps {
		if s.Status == "dry-run" {
			return "would change (dry run)"
		}
	}
	return "already up to date"
}
