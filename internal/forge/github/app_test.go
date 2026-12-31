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
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func testKey(t *testing.T) (*rsa.PrivateKey, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key, string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
}

// verifyJWT checks a JWT's RS256 signature against the App's public key and returns its claims.
func verifyJWT(t *testing.T, pub *rsa.PublicKey, jwt string) map[string]any {
	t.Helper()
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWT: %q", jwt)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
		t.Fatalf("the JWT's signature does not verify: %v", err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims map[string]any
	if err := json.Unmarshal(raw, &claims); err != nil {
		t.Fatal(err)
	}
	return claims
}

// fakeApp is GitHub for an App installed on o/r: it mints tokens tok-1, tok-2, … valid an hour from
// the client's clock, and records the Authorization of every other call.
type fakeApp struct {
	t         *testing.T
	pub       *rsa.PublicKey
	installed bool
	now       func() time.Time
	// permissions is the "permissions" member of the installation; empty omits it.
	permissions string

	mu     sync.Mutex
	minted int
	auths  []string // "path auth" of the calls made with an installation token
}

func (f *fakeApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	auth := r.Header.Get("Authorization")
	asApp := func() bool {
		claims := verifyJWT(f.t, f.pub, strings.TrimPrefix(auth, "Bearer "))
		if claims["iss"] != float64(1234) {
			f.t.Errorf("JWT issuer = %#v, want the App id 1234 as a number (GitHub refuses a string)", claims["iss"])
		}
		return true
	}
	switch path := r.URL.EscapedPath(); {
	case path == "/repos/o/r/installation" && asApp():
		if !f.installed {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		if f.permissions != "" {
			_, _ = fmt.Fprintf(w, `{"id":42,"permissions":%s}`, f.permissions)
			return
		}
		_, _ = fmt.Fprint(w, `{"id":42}`)
	case path == "/app/installations/42/access_tokens" && r.Method == http.MethodPost && asApp():
		raw, _ := io.ReadAll(r.Body)
		if string(raw) != `{"repositories":["r"]}` {
			f.t.Errorf("token request = %s, want it scoped to the repository", raw)
		}
		f.minted++
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"token":"tok-%d","expires_at":%q}`, f.minted, f.now().Add(time.Hour).Format(time.RFC3339))
	case path == "/app" && asApp():
		_, _ = fmt.Fprint(w, `{"slug":"ai-harness"}`)
	case path == "/users/ai-harness%5Bbot%5D":
		f.auths = append(f.auths, path+" "+auth)
		_, _ = fmt.Fprint(w, `{"id":99,"login":"ai-harness[bot]"}`)
	default:
		f.auths = append(f.auths, path+" "+auth)
		_, _ = fmt.Fprint(w, `{"id":700,"number":7,"state":"open"}`)
	}
}

func newApp(t *testing.T, installed bool) (*Client, *fakeApp, *time.Time) {
	t.Helper()
	key, pemKey := testKey(t)
	clock := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	f := &fakeApp{t: t, pub: &key.PublicKey, installed: installed, now: func() time.Time { return clock }}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c, err := New(forge.Config{URL: "https://github.com", Repo: "o/r", AppID: "1234", AppKey: pemKey})
	if err != nil {
		t.Fatal(err)
	}
	c.api, c.now = srv.URL, func() time.Time { return clock }
	return c, f, &clock
}

func TestTheAppsTokenIsMintedOnceAndRenewedBeforeItExpires(t *testing.T) {
	c, f, clock := newApp(t, true)
	ctx := context.Background()
	for range 3 {
		if _, err := c.GetIssue(ctx, 7); err != nil {
			t.Fatal(err)
		}
	}
	if f.minted != 1 {
		t.Fatalf("minted %d tokens for three calls within the hour, want 1", f.minted)
	}
	*clock = clock.Add(54 * time.Minute) // 6 min left: still good
	if _, err := c.GetIssue(ctx, 7); err != nil || f.minted != 1 {
		t.Fatalf("with 6 min left: minted %d, %v; want the same token", f.minted, err)
	}
	*clock = clock.Add(2 * time.Minute) // 4 min left: renewed
	if _, err := c.GetIssue(ctx, 7); err != nil || f.minted != 2 {
		t.Fatalf("with 4 min left: minted %d, %v; want a new token", f.minted, err)
	}
	want := []string{"Bearer tok-1", "Bearer tok-1", "Bearer tok-1", "Bearer tok-1", "Bearer tok-2"}
	for i, a := range f.auths {
		if !strings.HasSuffix(a, want[i]) {
			t.Errorf("call %d authenticated %q, want %s", i, a, want[i])
		}
	}
	user, token, err := c.GitCredentials(ctx)
	if err != nil || user != "x-access-token" || token != "tok-2" {
		t.Errorf("git credentials = %q, %q, %v; want x-access-token and the current token", user, token, err)
	}
}

func TestTheAppsBot(t *testing.T) {
	c, _, _ := newApp(t, true)
	login, err := c.Login(context.Background())
	if err != nil || login != "ai-harness[bot]" {
		t.Fatalf("login = %q, %v; want the App's bot", login, err)
	}
	if e := c.CommitEmail(login); e != "99+ai-harness[bot]@users.noreply.github.com" {
		t.Errorf("commit e-mail = %q", e)
	}
}

// Self-hosted runners share an IP address, so GitHub's anonymous rate limit runs out: the bot is read
// with the installation token when there is one, and without a token only when the App is not
// installed (#795).
func TestTheAppsBotDoesNotDependOnTheAnonymousRateLimit(t *testing.T) {
	tests := map[string]struct {
		installed bool
		// anonymousLimited answers 403 "API rate limit exceeded" to a user read with no token.
		anonymousLimited bool
		wantAuth         string
	}{
		"installed, the anonymous limit used up": {installed: true, anonymousLimited: true, wantAuth: "Bearer tok-1"},
		"not installed, read without a token":    {},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			c, f, _ := newApp(t, tt.installed)
			var auths []string // the Authorization of each read of the bot's user
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.EscapedPath() == "/users/ai-harness%5Bbot%5D" {
					auth := r.Header.Get("Authorization")
					auths = append(auths, auth)
					if auth == "" && tt.anonymousLimited {
						http.Error(w, `{"message":"API rate limit exceeded for 192.0.2.1."}`, http.StatusForbidden)
						return
					}
				}
				f.ServeHTTP(w, r)
			}))
			t.Cleanup(srv.Close)
			c.api = srv.URL

			login, err := c.Login(context.Background())
			if err != nil || login != "ai-harness[bot]" {
				t.Fatalf("login = %q, %v; want the App's bot", login, err)
			}
			if e := c.CommitEmail(login); e != "99+ai-harness[bot]@users.noreply.github.com" {
				t.Errorf("commit e-mail = %q, want it to hold the bot's user id", e)
			}
			if len(auths) == 0 || auths[len(auths)-1] != tt.wantAuth {
				t.Errorf("the bot's user was read with %q, want the last read with %q", auths, tt.wantAuth)
			}
		})
	}
}

// Only a missing installation makes the read of the bot go without a token: any other failure to get
// one is returned (#795).
func TestTheAppsBotIsNotReadWhenTheInstallationCannotBe(t *testing.T) {
	c, f, _ := newApp(t, true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/o/r/installation" {
			http.Error(w, `{"message":"Server Error"}`, http.StatusInternalServerError)
			return
		}
		f.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	c.api = srv.URL

	if login, err := c.Login(context.Background()); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Errorf("login = %q, %v; want the installation's error", login, err)
	}
	if len(f.auths) != 0 {
		t.Errorf("calls = %q, want no read of the bot's user", f.auths)
	}
}

func TestTheAppsBotIsReadWithTheOperatorsToken(t *testing.T) {
	c, f, _ := newApp(t, true)
	c.token = "operator"
	bot, err := c.AppBot(context.Background())
	if err != nil || bot != "ai-harness[bot]" {
		t.Fatalf("bot = %q, %v; want the App's bot", bot, err)
	}
	if len(f.auths) != 1 || !strings.HasSuffix(f.auths[0], " Bearer operator") || f.minted != 0 {
		t.Errorf("calls = %q, %d tokens minted; want one read with the operator's token", f.auths, f.minted)
	}
}

func TestAnAppNotInstalledOnTheRepository(t *testing.T) {
	c, _, _ := newApp(t, false)
	_, err := c.GetIssue(context.Background(), 7)
	if err == nil || !strings.Contains(err.Error(), "is the App installed there?") {
		t.Errorf("err = %v, want it to say the App may not be installed", err)
	}
}

func TestNewAuthentication(t *testing.T) {
	_, pemKey := testKey(t)
	key8, _ := rsa.GenerateKey(rand.Reader, 2048)
	der8, _ := x509.MarshalPKCS8PrivateKey(key8)
	pem8 := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der8}))
	base := forge.Config{URL: "https://github.com", Repo: "o/r"}
	tests := map[string]struct {
		token, id, key string
		wantErr        bool
	}{
		"a token":                 {token: "t"},
		"an App, PKCS#1 key":      {id: "1", key: pemKey},
		"an App, PKCS#8 key":      {id: "1", key: pem8},
		"neither":                 {wantErr: true},
		"an App without its key":  {id: "1", wantErr: true},
		"an App key that is junk": {id: "1", key: "not a key", wantErr: true},
		"an App id with spaces":   {id: " 1234\n", key: pemKey},
		"an App's Client ID":      {id: "Iv23liAbCdEf", key: pemKey},
		"an App's name":           {id: "ai-harness", key: pemKey, wantErr: true},
		"an App id in quotes":     {id: `"1234"`, key: pemKey, wantErr: true},
	}
	for name, tt := range tests {
		cfg := base
		cfg.Token, cfg.AppID, cfg.AppKey = tt.token, tt.id, tt.key
		if _, err := New(cfg); (err != nil) != tt.wantErr {
			t.Errorf("%s: err = %v, wantErr %t", name, err, tt.wantErr)
		}
	}
}

// GitHub wants the App id as a number in iss ("'Issuer' claim ('iss') must be an Integer"), and takes
// a client id as a string.
func TestTheJWTIssuer(t *testing.T) {
	key, _ := testKey(t)
	for id, want := range map[string]any{"1234": float64(1234), "Iv23liAbCdEf": "Iv23liAbCdEf"} {
		jwt, err := (&app{id: id, key: key}).jwt(time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if got := verifyJWT(t, &key.PublicKey, jwt)["iss"]; got != want {
			t.Errorf("iss for %q = %#v, want %#v", id, got, want)
		}
	}
}
