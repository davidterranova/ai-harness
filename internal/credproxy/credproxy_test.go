package credproxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TD-3: the proxy swaps the nonce for the credential, refuses a request without it, and the nonce shares
// nothing with the credential.
func TestProxySwapsTheNonce(t *testing.T) {
	const cred = "sk-ant-oat01-secret"
	var gotAuth, gotKey string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotKey = r.Header.Get("Authorization"), r.Header.Get("X-Api-Key")
		_, _ = w.Write([]byte("ok"))
	}))
	defer up.Close()

	tests := []struct {
		name       string
		bearer     bool
		header     func(nonce string) (string, string)
		wantStatus int
		wantAuth   string
		wantKey    string
	}{
		{"oauth bearer nonce", true, func(n string) (string, string) { return "Authorization", "Bearer " + n }, 200, "Bearer " + cred, ""},
		{"api key nonce", false, func(n string) (string, string) { return "X-Api-Key", n }, 200, "", cred},
		{"no nonce", true, func(string) (string, string) { return "X-Other", "x" }, 403, "", ""},
		{"wrong nonce", false, func(string) (string, string) { return "X-Api-Key", "nope" }, 403, "", ""},
		{"the credential itself", true, func(string) (string, string) { return "Authorization", "Bearer " + cred }, 403, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotAuth, gotKey = "", ""
			p, err := Start(up.URL, cred, tt.bearer)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = p.Close() }()
			if strings.Contains(p.Nonce, "sk-ant") || strings.Contains(cred, p.Nonce) {
				t.Fatalf("nonce looks like the credential")
			}
			req, _ := http.NewRequest(http.MethodPost, p.URL+"/v1/messages", strings.NewReader("{}"))
			k, v := tt.header(p.Nonce)
			req.Header.Set(k, v)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != tt.wantStatus {
				t.Fatalf("status %d, want %d", resp.StatusCode, tt.wantStatus)
			}
			if gotAuth != tt.wantAuth || gotKey != tt.wantKey {
				t.Errorf("upstream got Authorization %q, x-api-key %q", gotAuth, gotKey)
			}
		})
	}
}

func TestStartRefusesNoCredential(t *testing.T) {
	if _, err := Start(DefaultUpstream, "", true); err == nil {
		t.Fatal("started without a credential")
	}
}
