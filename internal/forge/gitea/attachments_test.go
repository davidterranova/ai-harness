package gitea

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestAttachments(t *testing.T) {
	const id, gone = "/attachments/5e05ad2f-eae5-4108-a2f8-9720215faa52", "/attachments/00000000-eae5-4108-a2f8-9720215faa52"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != id || r.Header.Get("Authorization") != "token t" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("data"))
	}))
	defer srv.Close()
	c, err := New(forge.Config{URL: srv.URL, Token: "t", Repo: "o/r"})
	if err != nil {
		t.Fatal(err)
	}
	want := forge.Attachment{Name: "plan", URL: srv.URL + id}
	for _, text := range []string{"![plan](" + id + ")", "![plan](/o/r" + id + ")", "[plan](" + srv.URL + id + ")", `<img src="` + srv.URL + "/o/r" + id + `" alt="plan">`} {
		if got := c.FindAttachments(text); len(got) != 1 || got[0] != want {
			t.Errorf("%s: found %+v, want %+v", text, got, want)
		}
	}
	for _, text := range []string{"![x](https://evil.test" + id + ")", "![x](/other/repo" + id + ")", "![x](https://evil.test/o/r" + id + ")"} {
		if got := c.FindAttachments(text); len(got) != 0 {
			t.Errorf("%s: found %+v, want none", text, got)
		}
	}
	if data, err := c.ReadAttachment(context.Background(), want.URL, 10); err != nil || string(data) != "data" {
		t.Errorf("read = %q, %v", data, err)
	}
	if _, err := c.ReadAttachment(context.Background(), srv.URL+gone, 10); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("read a missing attachment: %v, want ErrNotFound", err)
	}
	if _, err := c.ReadAttachment(context.Background(), "https://evil.test"+id, 10); err == nil {
		t.Error("another site's URL was accepted")
	}
}
