package github

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

const (
	testAsset = "https://github.com/user-attachments/assets/5e05ad2f-eae5-4108-a2f8-9720215faa52"
	testFile  = "https://github.com/user-attachments/files/36893583/Notes_v1.md"
)

type roundTrip func(*http.Request) (int, string)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := f(r)
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func attachmentClient(t *testing.T, f roundTrip) *Client {
	t.Helper()
	c, err := New(forge.Config{URL: "https://github.com", Repo: "o/r", Token: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	c.http = &http.Client{Transport: f}
	return c
}

func TestFindAttachments(t *testing.T) {
	c := attachmentClient(t, nil)
	got := c.FindAttachments(`<img width="330" alt="P01_aloe" src="` + testAsset + `" /> [Notes](` + testFile + `) https://github.com/o/r/pull/1 https://github.com/user-attachments/assets/short`)
	if len(got) != 2 || got[0] != (forge.Attachment{Name: "P01_aloe", URL: testAsset}) || got[1] != (forge.Attachment{Name: "Notes", URL: testFile}) {
		t.Errorf("found %+v", got)
	}
}

func TestReadAttachment(t *testing.T) {
	const signed = "https://private-user-images.githubusercontent.com/1/2-5e05ad2f.svg?jwt=J&x=1"
	for _, tc := range []struct {
		name, url string
		direct    int // the status of the attachment's own URL
		rendered  string
		want      string
		wantErr   error
		wantCalls int
	}{
		{"served to the token", testAsset, 200, "", "direct", nil, 1},
		{"signed for an App", testAsset, 404, `<img src="` + strings.ReplaceAll(signed, "&", "&amp;") + `">`, "signed", nil, 3},
		{"image without a signed link", testAsset, 404, `<img src="` + testAsset + `">`, "", forge.ErrNotFound, 2},
		{"signed link to another site", testAsset, 404, `<img src="https://evil.test/x">`, "", forge.ErrNotFound, 2},
		{"file for an App", testFile, 404, "", "", forge.ErrNotFound, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := attachmentClient(t, func(r *http.Request) (int, string) {
				calls++
				auth := r.Header.Get("Authorization")
				switch r.URL.String() {
				case tc.url:
					return tc.direct, "direct"
				case "https://api.github.com/markdown":
					body, _ := io.ReadAll(r.Body)
					if !strings.Contains(string(body), `"context":"o/r"`) || !strings.Contains(string(body), tc.url) {
						t.Errorf("markdown request = %s", body)
					}
					return 200, tc.rendered
				case signed:
					if auth != "" {
						t.Error("the token was sent with the signed link")
					}
					return 200, "signed"
				}
				t.Errorf("unexpected request to %s", r.URL)
				return 500, ""
			})
			data, err := c.ReadAttachment(context.Background(), tc.url, 100)
			if string(data) != tc.want || !errors.Is(err, tc.wantErr) || calls != tc.wantCalls {
				t.Errorf("got %q, %v after %d calls; want %q, %v after %d", data, err, calls, tc.want, tc.wantErr, tc.wantCalls)
			}
		})
	}
}

func TestReadAttachmentRefusesOtherURLs(t *testing.T) {
	c := attachmentClient(t, func(r *http.Request) (int, string) {
		t.Errorf("requested %s", r.URL)
		return 500, ""
	})
	for _, u := range []string{"https://evil.test/", "http://169.254.169.254/", testAsset + "/../../../o/private", testAsset + "?x=" + testAsset, "https://github.com/o/r", "https://github.com.evil.test/user-attachments/assets/5e05ad2f-eae5-4108-a2f8-9720215faa52"} {
		if _, err := c.ReadAttachment(context.Background(), u, 100); err == nil {
			t.Errorf("%s was accepted", u)
		}
	}
}
