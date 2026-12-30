// Command sitecheck checks the built site: `make site-check` runs it from site/, after the build. It
// prints each problem that internal/check finds, one line each, and exits 1 when there is one.
//
//	sitecheck [directory of the built site, public by default]
package main

import (
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/site/internal/check"
)

func main() {
	public := "public"
	if len(os.Args) > 1 {
		public = os.Args[1]
	}
	if err := run(public, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "sitecheck:", err)
		os.Exit(1)
	}
}

func run(public string, out io.Writer) error {
	text, err := os.ReadFile("hugo.yaml")
	if err != nil {
		return fmt.Errorf("read the configuration of the site: %w", err)
	}
	var config struct {
		BaseURL string `yaml:"baseURL"`
		Params  struct {
			Source string `yaml:"source"`
		} `yaml:"params"`
	}
	if err := yaml.Unmarshal(text, &config); err != nil {
		return fmt.Errorf("parse hugo.yaml: %w", err)
	}
	problems, err := check.Site{
		Files:    os.DirFS(public),
		Checkout: os.DirFS(".."),
		Address:  config.BaseURL,
		Mirror:   config.Params.Source,
	}.Problems()
	if err != nil {
		return err
	}
	for _, p := range problems {
		if _, err := fmt.Fprintln(out, p); err != nil {
			return fmt.Errorf("write the problems: %w", err)
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("the built site has %d problem(s)", len(problems))
	}
	return nil
}
