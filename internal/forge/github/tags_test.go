package github

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestTags(t *testing.T) {
	c, f := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /tags": ok(`[{"name":"v0.14.1","commit":{"sha":"abc"}},{"name":"latest","commit":{"sha":"def"}}]`),
	})
	got, err := c.Tags(context.Background())
	if err != nil || !slices.Equal(got, []string{"v0.14.1", "latest"}) {
		t.Fatalf("Tags = %v, %v", got, err)
	}
	if len(f.requests) != 1 || !strings.HasPrefix(f.requests[0], "GET /tags") {
		t.Errorf("requests = %v", f.requests)
	}
}

func TestTagCommitDate(t *testing.T) {
	const commit = `{"sha":"abc","author":{"date":"2026-12-01T10:00:00Z"},"committer":{"date":"2026-12-15T23:30:00-02:00"}}`
	want := time.Date(2026, 12, 16, 1, 30, 0, 0, time.UTC)
	tests := []struct {
		name    string
		routes  map[string]func(http.ResponseWriter, string)
		wantErr string
	}{
		{name: "a lightweight tag", routes: map[string]func(http.ResponseWriter, string){
			"GET /git/ref/tags/v0.14.1": ok(`{"ref":"refs/tags/v0.14.1","object":{"type":"commit","sha":"abc"}}`),
			"GET /git/commits/abc":      ok(commit),
		}},
		{name: "an annotated tag is peeled", routes: map[string]func(http.ResponseWriter, string){
			"GET /git/ref/tags/v0.14.1": ok(`{"object":{"type":"tag","sha":"t1"}}`),
			"GET /git/tags/t1":          ok(`{"sha":"t1","object":{"type":"commit","sha":"abc"}}`),
			"GET /git/commits/abc":      ok(commit),
		}},
		{name: "no such tag", routes: map[string]func(http.ResponseWriter, string){}, wantErr: "not found"},
		{name: "a tag of a tree", routes: map[string]func(http.ResponseWriter, string){
			"GET /git/ref/tags/v0.14.1": ok(`{"object":{"type":"tree","sha":"abc"}}`),
		}, wantErr: "points to a tree"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newFake(t, tt.routes)
			got, err := c.TagCommitDate(context.Background(), "v0.14.1")
			switch {
			case tt.wantErr == "not found":
				if !errors.Is(err, forge.ErrNotFound) {
					t.Fatalf("err = %v, want ErrNotFound", err)
				}
			case tt.wantErr != "":
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
			default:
				if err != nil || !got.Equal(want) || got.Location() != time.UTC {
					t.Errorf("TagCommitDate = %v, %v; want %v in UTC", got, err, want)
				}
			}
		})
	}
}
