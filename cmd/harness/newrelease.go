package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/upgrade"
)

// runNewRelease prints the newest release when it is newer than this engine, for the upgrade job of an
// onboarded repository; it prints nothing when there is none or when the repository's project.yaml
// says upgrades: off. Under upgrades: auto with a minimum age, it is the newest release that has reached
// that age. The reason goes to the log.
func runNewRelease(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	if len(args) != 0 {
		return errors.New("usage: harness new-release")
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	cfg, err := forgeConfig(getenv)
	if err != nil {
		return err
	}
	client, err := openForge(cfg)
	if err != nil {
		return err
	}
	branch, err := client.DefaultBranch(ctx)
	if err != nil {
		return fmt.Errorf("read the default branch: %w", err)
	}
	raw, _, err := client.FileContent(ctx, branch, upgrade.ProjectFile)
	if err != nil {
		return fmt.Errorf("read %s: %w", upgrade.ProjectFile, err)
	}
	proj, err := project.Decode([]byte(raw))
	if err != nil {
		return fmt.Errorf("%s: %w", upgrade.ProjectFile, err)
	}
	if proj.UpgradesOff {
		log.Info("no upgrade is proposed: upgrades is off", "file", upgrade.ProjectFile)
		return nil
	}
	host := newReleaseSums(getenv, cfg, log)
	if proj.UpgradesAuto && proj.UpgradesMinAge > 0 {
		return printOldEnough(ctx, host, proj.UpgradesMinAge, stdout, log)
	}
	newest, err := host.Newest(ctx)
	if err != nil {
		return err
	}
	if !onboard.Newer(newest, Version) {
		log.Info("the installed release is the newest", "installed", Version, "newest", newest)
		return nil
	}
	log.Info("a newer release is available", "installed", Version, "newest", newest)
	_, err = fmt.Fprintln(stdout, newest)
	return err
}

// Newest returns the tag of the newest release. The release page beside the downloads
// (<releases>/latest, for <releases>/download) redirects to <releases>/tag/<tag>, on Gitea and on
// GitHub; a mirror keeps that layout too.
func (r releaseSums) Newest(ctx context.Context) (string, error) {
	releases, ok := strings.CutSuffix(r.base, "/download")
	if !ok {
		return "", fmt.Errorf("cannot look for the newest release: %s does not end in /download, so it has no page of the latest release beside it (set upgrades: off to stop looking)", r.base)
	}
	u := releases + "/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", u, err)
	}
	if r.token != "" {
		req.Header.Set("Authorization", "token "+r.token)
	}
	client := *r.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 3 {
		return "", fmt.Errorf("read %s: %s, not a redirect to the latest release%s", u, resp.Status, r.hint(resp.StatusCode))
	}
	to, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", u, err)
	}
	dir, tag := path.Split(to.Path)
	if !strings.HasSuffix(dir, "/releases/tag/") || onboard.CheckVersion(tag) != nil {
		return "", fmt.Errorf("read %s: it redirects to %s, not to a release%s", u, to.Path, r.hint(http.StatusUnauthorized))
	}
	return tag, nil
}
