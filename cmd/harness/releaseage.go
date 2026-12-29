package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
)

const (
	// releasePageSize is how many releases a page of the list asks for; the host may give fewer.
	releasePageSize = 50
	// maxReleasePages bounds the pages read, for a host whose list never ends.
	maxReleasePages = 100
	// maxReleasePage bounds what is read of one page: each release comes with its notes.
	maxReleasePage = 32 << 20
)

// hostRelease is a release as the API of the release host lists it. Gitea and GitHub use the same names.
type hostRelease struct {
	Tag         string     `json:"tag_name"`
	PublishedAt *time.Time `json:"published_at"`
	Draft       bool       `json:"draft"`
	Prerelease  bool       `json:"prerelease"`
}

// printOldEnough prints the newest release after this engine that was published at least minAge ago, and
// logs the newer ones that are still too young.
func printOldEnough(ctx context.Context, host releaseSums, minAge time.Duration, stdout io.Writer, log *slog.Logger) error {
	releases, err := host.releases(ctx)
	if err != nil {
		return fmt.Errorf("upgrades_min_age is %s, and the age of the releases cannot be read: %w", minAge, err)
	}
	target, young, err := oldEnough(releases, Version, minAge, time.Now())
	if err != nil {
		return fmt.Errorf("upgrades_min_age is %s, and the age of the releases cannot be read from %s: %w", minAge, host.base, err)
	}
	for _, r := range young {
		log.Info("a newer release is still too young", "release", r.Tag, "published", r.PublishedAt.UTC().Format(time.RFC3339), "old_enough_at", r.PublishedAt.Add(minAge).UTC().Format(time.RFC3339), "min_age", minAge)
	}
	if target == "" {
		log.Info("no newer release is old enough", "installed", Version, "min_age", minAge, "too_young", len(young))
		return nil
	}
	log.Info("a newer release is old enough", "installed", Version, "target", target, "min_age", minAge)
	_, err = fmt.Fprintln(stdout, target)
	return err
}

// oldEnough picks, among the releases after installed, the newest one published at least minAge before
// now ("" when there is none), and lists those that are too young. Drafts, pre-releases and tags that are
// no release of the harness do not count. A newer release with no publication date is an error: its age is
// unknown, and so is whether the pick is the newest.
func oldEnough(releases []hostRelease, installed string, minAge time.Duration, now time.Time) (target string, young []hostRelease, err error) {
	known := false
	for _, r := range releases {
		if r.Draft || r.Prerelease || onboard.CheckVersion(r.Tag) != nil {
			continue
		}
		known = true
		if !onboard.Newer(r.Tag, installed) {
			continue
		}
		// A host may write a missing date as the zero time or as the epoch.
		if r.PublishedAt == nil || r.PublishedAt.Unix() <= 0 {
			return "", nil, fmt.Errorf("the host gives no publication date for %s", r.Tag)
		}
		switch {
		case now.Sub(*r.PublishedAt) < minAge:
			young = append(young, r)
		case target == "" || onboard.Newer(r.Tag, target):
			target = r.Tag
		}
	}
	if !known {
		return "", nil, errors.New("the host lists no release of the harness")
	}
	return target, young, nil
}

// releases lists the releases of the repository that holds the downloads, through the API of its host.
func (r releaseSums) releases(ctx context.Context) ([]hostRelease, error) {
	apis, err := releaseAPIs(r.base)
	if err != nil {
		return nil, err
	}
	var errs []error
	for _, api := range apis {
		list, err := r.listReleases(ctx, api)
		if err == nil {
			return list, nil
		}
		errs = append(errs, err)
	}
	return nil, errors.Join(errs...)
}

// releaseAPIs are the URLs that may list the releases whose downloads are under base: the one of
// github.com, else Gitea's, then the one of a GitHub Enterprise Server.
func releaseAPIs(base string) ([]string, error) {
	repo, ok := strings.CutSuffix(base, "/releases/download")
	if !ok {
		return nil, fmt.Errorf("%s does not end in /releases/download, so it has no list of releases beside it", base)
	}
	u, err := url.Parse(repo)
	if err != nil {
		return nil, fmt.Errorf("read the download URL: %w", err)
	}
	ownerPath, name := path.Split(u.Path)
	prefix, owner := path.Split(strings.TrimSuffix(ownerPath, "/"))
	if u.Host == "" || owner == "" || name == "" {
		return nil, fmt.Errorf("%s names no repository (<host>/<owner>/<repository>/releases/download)", base)
	}
	if h := strings.ToLower(u.Hostname()); h == "github.com" || h == "www.github.com" {
		return []string{(&url.URL{Scheme: "https", Host: "api.github.com", Path: "/repos/" + owner + "/" + name + "/releases"}).String()}, nil
	}
	var apis []string
	for _, api := range []string{"api/v1", "api/v3"} {
		at := url.URL{Scheme: u.Scheme, Host: u.Host, Path: strings.TrimSuffix(prefix, "/") + "/" + api + "/repos/" + owner + "/" + name + "/releases"}
		apis = append(apis, at.String())
	}
	return apis, nil
}

// listReleases reads every page of a list of releases. It ends at the first page that adds none: a host
// may give fewer than a page asks for, and a static mirror gives the same page for each number.
func (r releaseSums) listReleases(ctx context.Context, api string) ([]hostRelease, error) {
	// A draft may share its tag with a published release: neither hides the other.
	type key struct {
		tag               string
		draft, prerelease bool
	}
	var all []hostRelease
	seen := map[key]bool{}
	for page := 1; page <= maxReleasePages; page++ {
		// Gitea reads limit, GitHub per_page.
		list, err := r.releasePage(ctx, fmt.Sprintf("%s?limit=%d&per_page=%d&page=%d", api, releasePageSize, releasePageSize, page))
		if err != nil {
			return nil, err
		}
		added := false
		for _, rel := range list {
			if k := (key{rel.Tag, rel.Draft, rel.Prerelease}); !seen[k] {
				seen[k], added = true, true
				all = append(all, rel)
			}
		}
		if !added {
			return all, nil
		}
	}
	return nil, fmt.Errorf("read %s: the list of releases has more than %d pages", api, maxReleasePages)
}

func (r releaseSums) releasePage(ctx context.Context, u string) ([]hostRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", u, err)
	}
	if r.token != "" {
		req.Header.Set("Authorization", "token "+r.token)
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("read %s: %s, not a list of releases%s", u, resp.Status, r.hint(resp.StatusCode))
	}
	var list []hostRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReleasePage)).Decode(&list); err != nil {
		return nil, fmt.Errorf("read %s: the answer is not a list of releases: %w", u, err)
	}
	return list, nil
}
