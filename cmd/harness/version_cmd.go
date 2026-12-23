package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
)

// runVersion prints the build version (version.Build: the release, followed by -dev.<commit> for a build
// stamped with its commit): as text, or with --json as {"version":"<v>"}. The object is a
// stable interface: fields may be added, "version" is never renamed or retyped.
func runVersion(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the version as a JSON object")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("version: unexpected argument %q", fs.Arg(0))
	}
	build := version.Build()
	if !*asJSON {
		_, err := fmt.Fprintln(stdout, build)
		return err
	}
	out, err := json.Marshal(struct {
		Version string `json:"version"`
	}{build})
	if err != nil {
		return fmt.Errorf("encode version: %w", err)
	}
	_, err = fmt.Fprintf(stdout, "%s\n", out)
	return err
}
