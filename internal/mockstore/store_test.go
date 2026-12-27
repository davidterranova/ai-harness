package mockstore

import (
	"context"
	"encoding/xml"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// fakeS3 is a path-style bucket "b" that lists two keys a page and refuses an unsigned request.
type fakeS3 struct {
	mu      sync.Mutex
	objects map[string]string
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=key/") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	key := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/b"), "/")
	switch r.Method {
	case http.MethodPut:
		data, _ := io.ReadAll(r.Body)
		f.objects[key] = string(data)
	case http.MethodDelete:
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)
	case http.MethodGet:
		var keys []string
		for k := range f.objects {
			if strings.HasPrefix(k, r.URL.Query().Get("prefix")) && k > r.URL.Query().Get("continuation-token") {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		type object struct{ Key string }
		page := struct {
			XMLName               xml.Name `xml:"ListBucketResult"`
			Contents              []object
			IsTruncated           bool
			NextContinuationToken string
		}{}
		if len(keys) > 2 {
			keys, page.IsTruncated, page.NextContinuationToken = keys[:2], true, keys[1]
		}
		for _, k := range keys {
			page.Contents = append(page.Contents, object{k})
		}
		_ = xml.NewEncoder(w).Encode(page)
	}
}

func newStore(t *testing.T) (*Store, *fakeS3) {
	t.Helper()
	fake := &fakeS3{objects: map[string]string{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	return New(Config{Endpoint: srv.URL, Bucket: "b", Region: "us-east-1", PublicURL: "https://mocks.example.com", AccessKey: "key", SecretKey: "secret"}), fake
}

func TestCleanupKeepsOpenTickets(t *testing.T) {
	ctx := context.Background()
	for name, run := range map[string]func(Cleaner, int64) error{
		"sweep":  func(c Cleaner, _ int64) error { return c.Sweep(ctx) },
		"ticket": func(c Cleaner, n int64) error { return c.Ticket(ctx, n) },
	} {
		t.Run(name, func(t *testing.T) {
			store, fake := newStore(t)
			m := forge.NewMemory(nil)
			closed, err := m.CreateIssue(ctx, "closed", "", nil)
			if err != nil {
				t.Fatal(err)
			}
			open, err := m.CreateIssue(ctx, "open", "", nil)
			if err != nil {
				t.Fatal(err)
			}
			var link string
			for i := range 3 {
				key, err := Key("o/r", closed.Number, i+1, "list view.html")
				if err != nil {
					t.Fatal(err)
				}
				if err := store.Put(ctx, key, "text/html", []byte("<p>")); err != nil {
					t.Fatal(err)
				}
				link = store.URL(key)
			}
			kept, err := Key("o/r", open.Number, 1, "a.html")
			if err != nil {
				t.Fatal(err)
			}
			if err := store.Put(ctx, kept, "text/html", nil); err != nil {
				t.Fatal(err)
			}
			other := "o/other/1/x/1/a.html"
			fake.objects[other] = ""
			if err := m.EditIssueBody(ctx, closed.Number, "See [the list]("+link+") or "+link+" and https://example.com."); err != nil {
				t.Fatal(err)
			}
			if err := m.CloseIssue(ctx, closed.Number); err != nil {
				t.Fatal(err)
			}

			c := Cleaner{Store: store, Tickets: m, Repo: "o/r", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
			if err := run(c, closed.Number); err != nil {
				t.Fatal(err)
			}
			if err := c.Ticket(ctx, open.Number); err != nil {
				t.Fatal(err)
			}
			var left []string
			for k := range fake.objects {
				left = append(left, k)
			}
			slices.Sort(left)
			if want := []string{other, kept}; !slices.Equal(left, want) {
				t.Errorf("objects left = %v, want %v", left, want)
			}
			is, err := m.GetIssue(ctx, closed.Number)
			if err != nil {
				t.Fatal(err)
			}
			if want := "See the list (mock-up removed) or mock-up removed and https://example.com."; is.Body != want {
				t.Errorf("body = %q, want %q", is.Body, want)
			}
		})
	}
}

// The "GET Bucket (List Objects)" example of the Signature Version 4 documentation of S3.
func TestSignMatchesTheS3Example(t *testing.T) {
	s := New(Config{Region: "us-east-1", AccessKey: "AKIAIOSFODNN7EXAMPLE", SecretKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"})
	s.now = func() time.Time { return time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC) }
	req, err := http.NewRequest(http.MethodGet, "https://examplebucket.s3.amazonaws.com/?max-keys=2&prefix=J", nil)
	if err != nil {
		t.Fatal(err)
	}
	s.sign(req, nil)
	want := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request, " +
		"SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=34b48302e7b5fa45bde8084f4b7868a86f0a534bc59db6670ed5711ef69dc6f7"
	if got := req.Header.Get("Authorization"); got != want {
		t.Errorf("Authorization =\n%s\nwant\n%s", got, want)
	}
}

func TestKeyTakesAFileNameOnly(t *testing.T) {
	for _, file := range []string{"", ".", "..", "a/b.html", "../x.html", `a\b.html`} {
		if _, err := Key("o/r", 1, 1, file); err == nil {
			t.Errorf("Key(%q) accepted", file)
		}
	}
}

func TestConfigFromEnv(t *testing.T) {
	full := map[string]string{
		"HARNESS_MOCKS_ENDPOINT": "https://s3.example.com/", "HARNESS_MOCKS_BUCKET": "b",
		"HARNESS_MOCKS_PUBLIC_URL": "https://m.example.com", "HARNESS_MOCKS_ACCESS_KEY": "k", "HARNESS_MOCKS_SECRET_KEY": "s",
	}
	without := func(name string) map[string]string {
		out := map[string]string{}
		for k, v := range full {
			if k != name {
				out[k] = v
			}
		}
		return out
	}
	for name, tc := range map[string]struct {
		env     map[string]string
		ok, err bool
	}{
		"none":   {env: nil},
		"full":   {env: full, ok: true},
		"partly": {env: without("HARNESS_MOCKS_BUCKET"), err: true},
	} {
		t.Run(name, func(t *testing.T) {
			_, ok, err := ConfigFromEnv(func(k string) string { return tc.env[k] })
			if ok != tc.ok || (err != nil) != tc.err {
				t.Errorf("ok = %t, err = %v", ok, err)
			}
		})
	}
}
