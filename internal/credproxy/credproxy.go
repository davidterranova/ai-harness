// Package credproxy is the credential proxy of a job (#444 TD-3): the claude process reaches Anthropic
// through it, holding a per-run nonce only, and the proxy swaps the nonce for the real credential. It
// listens on loopback in the engine's network namespace, which the sandbox cannot reach (FR-4). It
// never logs a header, the nonce or the credential (NFR-2). It is a leaf.
package credproxy

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

// DefaultUpstream is Anthropic's API.
const DefaultUpstream = "https://api.anthropic.com"

// The headers that carry a credential: an API key, or an OAuth token as a bearer.
const (
	headerAPIKey = "X-Api-Key"
	headerAuth   = "Authorization"
)

// Proxy swaps the nonce of a request for the credential and forwards it upstream.
type Proxy struct {
	// Nonce is the value the claude process holds.
	Nonce string
	// URL is where the proxy listens, for ANTHROPIC_BASE_URL.
	URL string

	credential string
	bearer     bool
	srv        *http.Server
}

// Start starts a proxy on 127.0.0.1 that forwards to upstream with credential: sent as a bearer token
// when bearer is true (oauth_token), else as x-api-key (api_key). A request without the nonce is
// refused with 403 and reaches no one.
func Start(upstream, credential string, bearer bool) (*Proxy, error) {
	if credential == "" {
		return nil, errors.New("credential proxy: no credential")
	}
	u, err := url.Parse(upstream)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("credential proxy: bad upstream URL %q", upstream)
	}
	nonce, err := newNonce()
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("credential proxy: listen: %w", err)
	}
	p := &Proxy{Nonce: nonce, URL: "http://" + ln.Addr().String(), credential: credential, bearer: bearer}
	rp := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(u)
			r.Out.Header.Del(headerAPIKey)
			r.Out.Header.Del(headerAuth)
			if p.bearer {
				r.Out.Header.Set(headerAuth, "Bearer "+p.credential)
			} else {
				r.Out.Header.Set(headerAPIKey, p.credential)
			}
		},
		FlushInterval: -1,
		// The default handler logs the error, which may name the URL; the client sees a 502 either way.
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) { w.WriteHeader(http.StatusBadGateway) },
	}
	p.srv = &http.Server{Handler: p.guard(rp), ErrorLog: nil}
	go func() { _ = p.srv.Serve(ln) }()
	return p, nil
}

// guard refuses a request that does not carry the nonce.
func (p *Proxy) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !p.hasNonce(r.Header) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (p *Proxy) hasNonce(h http.Header) bool {
	got := h.Get(headerAPIKey)
	if got == "" {
		got, _ = strings.CutPrefix(h.Get(headerAuth), "Bearer ")
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(p.Nonce)) == 1
}

// Close stops the proxy.
func (p *Proxy) Close() error {
	return p.srv.Shutdown(context.Background())
}

// newNonce is 32 random bytes, hex: it shares no prefix with a credential.
func newNonce() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("credential proxy: make the nonce: %w", err)
	}
	return hex.EncodeToString(b), nil
}
