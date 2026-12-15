package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
)

// Where the token that reads a release comes from, for the log. The value is never logged.
const (
	tokenFromDownload = "HARNESS_DOWNLOAD_TOKEN"
	tokenFromForge    = "FORGE_TOKEN"
	tokenNone         = "none"
)

// maxChecksumFile bounds what is read of a checksum file: it holds a few lines.
const maxChecksumFile = 1 << 20

// checksumLine is a line of a checksum file: a SHA-256 and a file name.
var checksumLine = regexp.MustCompile(`(?m)^[0-9a-fA-F]{64}\s+\*?\S+$`)

// releaseSums reads the checksum file of a release from the release host and returns its SHA-256,
// which onboarding pins into the generated workflows (Q1 of the plan). It implements
// onboard.ReleaseSums.
type releaseSums struct {
	base   string // <base>/<version>/<file>, as install.sh reads HARNESS_DOWNLOAD_URL
	token  string
	source string
	client *http.Client
	log    *slog.Logger
}

var _ onboard.ReleaseSums = releaseSums{}

// newReleaseSums reads the operator's environment: HARNESS_DOWNLOAD_URL is the base (a mirror, as
// the install step reads it from the repository's variable), else the public release URL. cfg is the
// forge the command works on, whose token reads the release when it is on the same host.
func newReleaseSums(getenv func(string) string, cfg forge.Config, log *slog.Logger) releaseSums {
	base := strings.TrimRight(strings.TrimSpace(getenv("HARNESS_DOWNLOAD_URL")), "/")
	if base == "" {
		base = onboard.DefaultDownloadURL
	}
	token, source := downloadToken(getenv, cfg.URL, cfg.Token, base)
	return releaseSums{base: base, token: token, source: source, client: &http.Client{Timeout: 30 * time.Second}, log: log}
}

// downloadToken picks the credential that reads the release host: the operator's
// HARNESS_DOWNLOAD_TOKEN, else the forge token (FORGE_TOKEN) when the base URL is on the forge's
// own host (the release host is usually the Gitea instance the operator already has a token for),
// else none.
func downloadToken(getenv func(string) string, forgeURL, forgeToken, base string) (token, source string) {
	if t := strings.TrimSpace(getenv("HARNESS_DOWNLOAD_TOKEN")); t != "" {
		return t, tokenFromDownload
	}
	if t := strings.TrimSpace(forgeToken); t != "" && sameHost(base, forgeURL) {
		return t, tokenFromForge
	}
	return "", tokenNone
}

func sameHost(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	return errA == nil && errB == nil && ua.Host != "" && strings.EqualFold(ua.Host, ub.Host)
}

func (r releaseSums) SumsSHA256(ctx context.Context, version string) (string, error) {
	u := fmt.Sprintf("%s/%s/harness_%s_checksums.txt", r.base, version, version)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", u, err)
	}
	if r.token != "" {
		req.Header.Set("Authorization", "token "+r.token)
	}
	r.log.Info("reading the release's checksum file", "url", u, "token", r.source)
	resp, err := r.client.Do(req)
	if err != nil {
		// A *url.Error holds the URL, never a header.
		return "", fmt.Errorf("read %s: %w", u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("read %s: %s%s", u, resp.Status, r.hint(resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxChecksumFile))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", u, err)
	}
	// A host that asks to sign in answers 200 with its login page: pin nothing of the sort.
	if !checksumLine.Match(body) {
		return "", fmt.Errorf("read %s: the answer is not a checksum file%s", u, r.hint(http.StatusUnauthorized))
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

// hint says what to try when the host refuses or answers something else.
func (r releaseSums) hint(status int) string {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		if r.source == tokenNone {
			return " (if the release host requires sign-in, set HARNESS_DOWNLOAD_TOKEN to a read-only token of it)"
		}
		return fmt.Sprintf(" (the token from %s was sent; check that it can read the release, or that the release exists)", r.source)
	}
	return ""
}
