package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/digest"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge/gitea"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// runDigest posts the weekly digest issue in GITEA_REPO (ai-harness), covering that repository and
// every repository of the registry, read with the bot's token.
func runDigest(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("digest", flag.ContinueOnError)
	fs.SetOutput(stderr)
	registry := fs.String("registry", "projects", "directory of the onboarded repositories' registry files")
	days := fs.Int("days", 7, "length of the period, in days, ending now")
	dryRun := fs.Bool("dry-run", false, "print the digest instead of posting it")
	botFlag := fs.String("bot", "", "login of the harness account whose comments report runs; the token's owner when empty")
	if err := fs.Parse(args); err != nil {
		return err
	}
	home := getenv("GITEA_REPO")
	repos, err := registryRepos(*registry)
	if err != nil {
		return err
	}
	repos = append([]string{home}, repos...)

	homeClient, err := gitea.New(getenv("GITEA_URL"), getenv("GITEA_TOKEN"), home, workflow.ExclusiveScopes)
	if err != nil {
		return err
	}
	bot := *botFlag
	if bot == "" {
		if bot, err = homeClient.Whoami(ctx); err != nil {
			return err
		}
	}
	to := time.Now()
	from := to.AddDate(0, 0, -*days)
	var collected []digest.Repo
	seen := map[string]bool{}
	for _, name := range repos {
		if seen[name] {
			continue
		}
		seen[name] = true
		c, err := gitea.New(getenv("GITEA_URL"), getenv("GITEA_TOKEN"), name, workflow.ExclusiveScopes)
		if err != nil {
			return err
		}
		collected = append(collected, digest.Collect(ctx, name, c, bot, from))
	}
	body := digest.Render(collected, from, to, getenv("GITEA_URL"))
	if runID := getenv("GITHUB_RUN_ID"); runID != "" {
		body += fmt.Sprintf("\n<sub>Posted by `harness digest` · [run](%s/%s/actions/runs/%s)</sub>\n", strings.TrimRight(getenv("GITEA_URL"), "/"), home, runID)
	}
	title := digest.Title(to)
	if *dryRun {
		_, err := fmt.Fprintf(stdout, "# %s\n\n%s", title, body)
		return err
	}
	is, err := digest.Publish(ctx, homeClient, title, body)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "posted #%d: %s\n", is.Number, title)
	return err
}

// registryRepos reads the repository names of the registry files (projects/<owner>__<repo>.yaml).
func registryRepos(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []string
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var entry struct {
			Repository string `yaml:"repository"`
		}
		if err := yaml.Unmarshal(raw, &entry); err != nil || entry.Repository == "" {
			return nil, fmt.Errorf("%s: no repository: %v", f, err)
		}
		out = append(out, entry.Repository)
	}
	return out, nil
}
