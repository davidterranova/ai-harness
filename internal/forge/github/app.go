package github

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// The GitHub App side of the client (G14): the bot is an App installed on the repository, and the
// adapter mints the installation tokens it acts with, and mints a new one before the last expires.

// renewBefore is how long before its expiry a token is replaced.
const renewBefore = 5 * time.Minute

// app is the App the client acts as, when it has no fixed token.
type app struct {
	id  string
	key *rsa.PrivateKey

	token   string
	expires time.Time
	slug    string // the App's slug; its bot's login is slug + "[bot]"
}

// parseKey reads the App's private key: PKCS#1, as GitHub hands it out, or PKCS#8.
func parseKey(pemKey string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(pemKey)))
	if block == nil {
		return nil, errors.New("github: the App key is not PEM")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("github: the App key: %w", err)
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("github: the App key is not an RSA key")
	}
	return rk, nil
}

// validAppID tells whether an id can name a GitHub App in a JWT: its App ID, a number, or its Client
// ID, which starts with "Iv".
func validAppID(id string) bool {
	if _, err := strconv.ParseInt(id, 10, 64); err == nil {
		return true
	}
	return strings.HasPrefix(id, "Iv") && !strings.ContainsAny(id, " \t\n\"'")
}

// issuer is the JWT's iss claim: GitHub wants the App id as a number, and takes the App's client id
// (Iv23…) as a string.
func (a *app) issuer() any {
	if n, err := strconv.ParseInt(a.id, 10, 64); err == nil {
		return n
	}
	return a.id
}

// jwt signs the short-lived token that authenticates as the App itself (RS256). Its issued-at is a
// minute in the past, against clock drift; GitHub allows at most ten minutes.
func (a *app) jwt(now time.Time) (string, error) {
	enc := base64.RawURLEncoding
	header := enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claims, err := json.Marshal(map[string]any{"iat": now.Add(-time.Minute).Unix(), "exp": now.Add(9 * time.Minute).Unix(), "iss": a.issuer()})
	if err != nil {
		return "", err
	}
	signed := header + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signed))
	sig, err := rsa.SignPKCS1v15(rand.Reader, a.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signed + "." + enc.EncodeToString(sig), nil
}

// asApp calls the API authenticated as the App itself, with a fresh JWT.
func (c *Client) asApp(ctx context.Context, method, path string, body, out any) error {
	jwt, err := c.app.jwt(c.now())
	if err != nil {
		return err
	}
	return c.call(ctx, "Bearer "+jwt, method, path, body, out)
}

// authorization returns the header value of an API call: the fixed token, or the App's installation
// token, minted when there is none or it expires soon.
func (c *Client) authorization(ctx context.Context) (string, error) {
	if c.token != "" {
		return "Bearer " + c.token, nil
	}
	token, err := c.installationToken(ctx)
	if err != nil {
		return "", err
	}
	return "Bearer " + token, nil
}

// installationToken returns a token of the App's installation on the repository, scoped to it.
func (c *Client) installationToken(ctx context.Context) (string, error) {
	c.appMu.Lock()
	defer c.appMu.Unlock()
	if c.app.token != "" && c.now().Before(c.app.expires.Add(-renewBefore)) {
		return c.app.token, nil
	}
	var inst struct {
		ID int64 `json:"id"`
	}
	if err := c.asApp(ctx, http.MethodGet, c.repoPath("/installation"), nil, &inst); err != nil {
		return "", fmt.Errorf("the App's installation on %s (is the App installed there?): %w", c.repo, err)
	}
	_, name, _ := strings.Cut(c.repo, "/")
	var tok struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	scope := map[string][]string{"repositories": {name}}
	if err := c.asApp(ctx, http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", inst.ID), scope, &tok); err != nil {
		return "", fmt.Errorf("mint an installation token: %w", err)
	}
	if tok.Token == "" {
		return "", errors.New("github: the installation token came back empty")
	}
	c.app.token, c.app.expires = tok.Token, tok.ExpiresAt
	return tok.Token, nil
}

// appLogin returns the login of the App's bot, <slug>[bot], and its user id, which GitHub's
// no-reply e-mail needs.
func (c *Client) appLogin(ctx context.Context) (string, int64, error) {
	c.appMu.Lock()
	slug := c.app.slug
	c.appMu.Unlock()
	if slug == "" {
		var a struct {
			Slug string `json:"slug"`
		}
		if err := c.asApp(ctx, http.MethodGet, "/app", nil, &a); err != nil {
			return "", 0, fmt.Errorf("read the App: %w", err)
		}
		c.appMu.Lock()
		c.app.slug, slug = a.Slug, a.Slug
		c.appMu.Unlock()
	}
	login := slug + "[bot]"
	// Read the bot's user as the client acts, with an operator's token or the installation token:
	// GitHub limits requests without a token per IP address, which self-hosted runners share. An App
	// not installed on the repository has no token, and the user is public: read it without one.
	auth, err := c.authorization(ctx)
	if err != nil && !errors.Is(err, forge.ErrNotFound) {
		return "", 0, fmt.Errorf("authenticate to read the App's bot %s: %w", login, err)
	}
	var u apiUser
	if err := c.call(ctx, auth, http.MethodGet, "/users/"+url.PathEscape(login), nil, &u); err != nil {
		return "", 0, fmt.Errorf("read the App's bot %s: %w", login, err)
	}
	return login, u.ID, nil
}
