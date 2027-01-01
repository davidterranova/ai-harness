package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/advise"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// adviseOptions are the flags of `harness advise`.
type adviseOptions struct {
	dir, format string
	input       advise.Input
}

// adviseFlags declares the flags of `harness advise`. Their names are a contract with the callers (NFR-5
// of #800): none is renamed. Each value is checked as it is read, so that an empty one is refused and not
// taken for a flag left out.
func adviseFlags(stderr io.Writer) (*flag.FlagSet, *adviseOptions) {
	opt := &adviseOptions{format: advise.FormatText}
	fs := flag.NewFlagSet("advise", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opt.dir, "dir", ".", "directory that holds the setup files, laid out as in the repository; it need not be a git checkout")
	fs.Func("format", "output format: "+strings.Join(advise.Formats, ", ")+" (default "+advise.FormatText+")", func(v string) error {
		opt.format = v
		return advise.CheckFormat(v)
	})
	fs.Func(advise.FlagPlatform, "platform of the repository: "+strings.Join(forge.Kinds, ", "), func(v string) error {
		if !slices.Contains(forge.Kinds, v) {
			return fmt.Errorf("unknown platform; use one of %s", strings.Join(forge.Kinds, ", "))
		}
		opt.input.Platform = v
		return nil
	})
	fs.Func(advise.FlagDefaultBranch, "default branch of the repository", func(v string) error {
		if v == "" {
			return errors.New("the name is empty")
		}
		opt.input.DefaultBranch = v
		return nil
	})
	fs.BoolVar(&opt.input.Private, "private", false, "the repository is private")
	fs.Func(advise.FlagUnreadable, "path that could not be read, relative to the directory; a directory covers everything under it (repeatable)", func(v string) error {
		switch {
		case v == "":
			return errors.New("the path is empty")
		case !filepath.IsLocal(v):
			return errors.New("the path must be relative and stay inside the directory")
		}
		opt.input.Unreadable = append(opt.input.Unreadable, filepath.ToSlash(filepath.Clean(v)))
		return nil
	})
	return fs, opt
}

// runAdvise prints the setup improvements available to the repository whose files are in --dir. It gets
// its arguments and the two output streams only: no environment, no forge and no logger, so that it can
// use none of them (TD-11 of #800).
func runAdvise(args []string, stdout, stderr io.Writer) error {
	fs, opt := adviseFlags(stderr)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("advise: unexpected argument %q", fs.Arg(0))
	}
	// A root, so that a symbolic link of the setup cannot lead to the caller's own files.
	root, err := os.OpenRoot(opt.dir)
	if err != nil {
		return fmt.Errorf("advise: open the directory %q: %w", opt.dir, err)
	}
	defer func() { _ = root.Close() }()
	result, err := advise.Run(root.FS(), opt.input)
	if err != nil {
		return fmt.Errorf("advise: directory %q: %w", opt.dir, err)
	}
	return result.Write(stdout, opt.format)
}
