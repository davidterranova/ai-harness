package forge

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestFindLinkedNames(t *testing.T) {
	link := regexp.MustCompile(`(https://f\.test/a/\w+)`)
	const u = "https://f.test/a/"
	for _, tc := range []struct {
		name, text string
		want       []Attachment
	}{
		{"none", "no link, https://example.com/a/x", nil},
		{"markdown image", "![a plan](" + u + "x)", []Attachment{{"a plan", u + "x"}}},
		{"markdown link", "[notes.md](" + u + "x)", []Attachment{{"notes.md", u + "x"}}},
		{"img tag", `<img width="3" alt="P&amp;1" src="` + u + `x" />`, []Attachment{{"P&1", u + "x"}}},
		{"bare", "see " + u + "x.", []Attachment{{"x", u + "x"}}},
		{"empty alt", "![](" + u + "x)", []Attachment{{"x", u + "x"}}},
		{"first name wins", `<img alt="one" src="` + u + `x"> ![two](` + u + "x)", []Attachment{{"one", u + "x"}}},
		{"once, in order", u + "y ![b](" + u + "x) " + u + "y", []Attachment{{"y", u + "y"}, {"b", u + "x"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := FindLinked(tc.text, link, func(l string) string { return l }); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestFetchAttachment(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte("12345"))
		case "/private":
			http.Redirect(w, r, "/user/login", http.StatusFound)
		case "/user/login":
			_, _ = w.Write([]byte("<html>sign in</html>"))
		case "/forbidden":
			w.WriteHeader(http.StatusForbidden)
		case "/broken":
			w.WriteHeader(http.StatusBadGateway)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	for _, tc := range []struct {
		path  string
		limit int64
		want  error
	}{
		{"/ok", 5, nil}, {"/ok", 4, ErrTooLarge}, {"/gone", 9, ErrNotFound}, {"/private", 99, ErrNotFound}, {"/forbidden", 9, ErrForbidden},
	} {
		data, err := FetchAttachment(context.Background(), srv.Client(), srv.URL+tc.path, "", "x", tc.limit)
		if !errors.Is(err, tc.want) || (tc.want == nil && string(data) != "12345") {
			t.Errorf("%s limit %d = %q, %v, want %v", tc.path, tc.limit, data, err, tc.want)
		}
	}
	if _, err := FetchAttachment(context.Background(), srv.Client(), srv.URL+"/broken", "", "x", 9); err == nil {
		t.Error("a 502 is not an error")
	}
}

// A signed URL grants access to the file: it never shows in an error, which is logged and posted.
func TestFetchAttachmentHidesTheURL(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close() // refuses connections
	for _, target := range []string{srv.URL + "/x?jwt=SECRET", "http://bad host/?jwt=SECRET"} {
		_, err := FetchAttachment(context.Background(), http.DefaultClient, target, "", "the image", 9)
		if err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("error = %v, want one without the URL", err)
		}
	}
}
