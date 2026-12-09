package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
)

// runVersion prints the engine version: as text, or with --json as {"version":"<v>"}. The object is a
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
	if !*asJSON {
		_, err := fmt.Fprintln(stdout, Version)
		return err
	}
	out, err := json.Marshal(struct {
		Version string `json:"version"`
	}{Version})
	if err != nil {
		return fmt.Errorf("encode version: %w", err)
	}
	_, err = fmt.Fprintf(stdout, "%s\n", out)
	return err
}
