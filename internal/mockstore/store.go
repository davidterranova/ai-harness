// Package mockstore keeps the interface mock-ups of tickets in an S3-compatible bucket, and removes
// them when their ticket closes (docs/plans/ux-designer.md). Only the engine holds its keys.
package mockstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

// Config says where the mock-ups are kept. It comes from Actions variables and secrets, never from
// the repository.
type Config struct {
	Endpoint  string // the S3 API, e.g. https://s3.example.com; path-style addressing
	Region    string
	Bucket    string
	PublicURL string // where an object is read: PublicURL + "/" + key
	AccessKey string
	SecretKey string
}

const envPrefix = "HARNESS_MOCKS_"

// SecretVars are the variables that hold the store's keys: no agent process gets them.
var SecretVars = []string{envPrefix + "ACCESS_KEY", envPrefix + "SECRET_KEY"}

// ConfigFromEnv reads HARNESS_MOCKS_ENDPOINT, _BUCKET, _PUBLIC_URL, _ACCESS_KEY, _SECRET_KEY and
// _REGION (default us-east-1). It reports false when none of the first five is set: no store is
// configured. Some of them without the others is an error.
func ConfigFromEnv(getenv func(string) string) (Config, bool, error) {
	var missing []string
	set := 0
	read := func(name string) string {
		v := strings.TrimSpace(getenv(envPrefix + name))
		if v == "" {
			missing = append(missing, envPrefix+name)
		} else {
			set++
		}
		return v
	}
	cfg := Config{
		Endpoint:  strings.TrimRight(read("ENDPOINT"), "/"),
		Bucket:    read("BUCKET"),
		PublicURL: strings.TrimRight(read("PUBLIC_URL"), "/"),
		AccessKey: read("ACCESS_KEY"),
		SecretKey: read("SECRET_KEY"),
		Region:    strings.TrimSpace(getenv(envPrefix + "REGION")),
	}
	if set == 0 {
		return Config{}, false, nil
	}
	if len(missing) > 0 {
		return Config{}, false, fmt.Errorf("the mock-up store is partly configured: %s not set", strings.Join(missing, ", "))
	}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	for _, u := range []string{cfg.Endpoint, cfg.PublicURL} {
		if p, err := url.Parse(u); err != nil || p.Host == "" || (p.Scheme != "https" && p.Scheme != "http") {
			return Config{}, false, fmt.Errorf("the mock-up store: %q is not an http(s) URL", u)
		}
	}
	return cfg, true, nil
}

// Store is a bucket of mock-ups.
type Store struct {
	cfg  Config
	http *http.Client
	now  func() time.Time
}

// New returns the store cfg names.
func New(cfg Config) *Store {
	return &Store{cfg: cfg, http: &http.Client{Timeout: time.Minute}, now: time.Now}
}

// RepoPrefix starts the key of every mock-up of a repository ("owner/name").
func RepoPrefix(repo string) string { return repo + "/" }

// TicketPrefix starts the key of every mock-up of a ticket.
func TicketPrefix(repo string, ticket int64) string {
	return RepoPrefix(repo) + strconv.FormatInt(ticket, 10) + "/"
}

// Key is a new key for one file of a ticket's design round. Its random part is what keeps the
// public URL from being guessed, so the engine picks it, never an agent.
func Key(repo string, ticket int64, round int, file string) (string, error) {
	name := path.Base(file)
	if name != file || name == "." || name == ".." || strings.ContainsAny(name, `\`) {
		return "", fmt.Errorf("mock-up %q is not a file name", file)
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random key: %w", err)
	}
	return fmt.Sprintf("%s%s/%d/%s", TicketPrefix(repo, ticket), hex.EncodeToString(b), round, name), nil
}

// URL is where a person reads the object at key.
func (s *Store) URL(key string) string { return s.cfg.PublicURL + "/" + escapeKey(key) }

// Put writes one object.
func (s *Store) Put(ctx context.Context, key, contentType string, data []byte) error {
	_, err := s.do(ctx, http.MethodPut, key, nil, contentType, data)
	if err != nil {
		return fmt.Errorf("put %s: %w", key, err)
	}
	return nil
}

// Delete removes one object; removing one that is not there is not an error.
func (s *Store) Delete(ctx context.Context, key string) error {
	if _, err := s.do(ctx, http.MethodDelete, key, nil, "", nil); err != nil {
		return fmt.Errorf("delete %s: %w", key, err)
	}
	return nil
}

// List returns every key that starts with prefix.
func (s *Store) List(ctx context.Context, prefix string) ([]string, error) {
	var keys []string
	token := ""
	for {
		q := url.Values{"list-type": {"2"}, "prefix": {prefix}}
		if token != "" {
			q.Set("continuation-token", token)
		}
		body, err := s.do(ctx, http.MethodGet, "", q, "", nil)
		if err != nil {
			return nil, fmt.Errorf("list %s: %w", prefix, err)
		}
		var page struct {
			Contents []struct {
				Key string `xml:"Key"`
			} `xml:"Contents"`
			IsTruncated bool   `xml:"IsTruncated"`
			Next        string `xml:"NextContinuationToken"`
		}
		if err := xml.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("list %s: %w", prefix, err)
		}
		for _, c := range page.Contents {
			// A store that ignored the prefix must not make the caller delete other objects.
			if strings.HasPrefix(c.Key, prefix) {
				keys = append(keys, c.Key)
			}
		}
		if !page.IsTruncated {
			return keys, nil
		}
		if page.Next == "" || page.Next == token {
			return nil, errors.New("list " + prefix + ": the store gave a truncated page with no way on")
		}
		token = page.Next
	}
}

// maxResponse bounds what is read of a response: a list page holds at most 1000 keys.
const maxResponse = 4 << 20

func (s *Store) do(ctx context.Context, method, key string, q url.Values, contentType string, data []byte) ([]byte, error) {
	u := s.cfg.Endpoint + "/" + escape(s.cfg.Bucket)
	if key != "" {
		u += "/" + escapeKey(key)
	}
	if len(q) > 0 {
		u += "?" + canonicalQuery(q)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	s.sign(req, data)
	res, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxResponse))
	if err != nil {
		return nil, err
	}
	if res.StatusCode/100 != 2 {
		return nil, fmt.Errorf("%s: %s", res.Status, firstBytes(body, 300))
	}
	return body, nil
}

func firstBytes(b []byte, n int) string {
	if len(b) > n {
		b = b[:n]
	}
	return strings.TrimSpace(string(b))
}
