package gitea

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func send(status int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, body)
	}
}

func TestTags(t *testing.T) {
	full := "[" + strings.TrimSuffix(strings.Repeat(`{"name":"t"},`, pageSize), ",") + "]"
	c, requests := fakeActions(t, map[string]func(http.ResponseWriter){
		"GET /tags?limit=50&page=1": send(http.StatusOK, full),
		"GET /tags?limit=50&page=2": send(http.StatusOK, `[{"name":"v0.14.1"}]`),
	})
	got, err := c.Tags(context.Background())
	if err != nil || len(got) != pageSize+1 || got[pageSize] != "v0.14.1" {
		t.Fatalf("Tags = %d names (last %q), %v; want both pages", len(got), got[len(got)-1], err)
	}
	if len(*requests) != 2 {
		t.Errorf("requests = %v, want two pages", *requests)
	}
}

func TestTagCommitDate(t *testing.T) {
	tests := []struct {
		name    string
		routes  map[string]func(http.ResponseWriter)
		want    time.Time
		wantErr error
	}{
		{name: "the committer date in UTC", routes: map[string]func(http.ResponseWriter){
			"GET /tags/v0.14.1":    send(http.StatusOK, `{"name":"v0.14.1","id":"tagobj","commit":{"sha":"abc"}}`),
			"GET /git/commits/abc": send(http.StatusOK, `{"sha":"abc","commit":{"author":{"date":"2026-12-01T10:00:00Z"},"committer":{"date":"2026-12-15T23:30:00-02:00"}}}`),
		}, want: time.Date(2026, 12, 16, 1, 30, 0, 0, time.UTC)},
		{name: "no such tag", routes: map[string]func(http.ResponseWriter){}, wantErr: forge.ErrNotFound},
		{name: "the commit cannot be read", routes: map[string]func(http.ResponseWriter){
			"GET /tags/v0.14.1":    send(http.StatusOK, `{"commit":{"sha":"abc"}}`),
			"GET /git/commits/abc": send(http.StatusInternalServerError, `{"message":"boom"}`),
		}, wantErr: errors.New("read the commit of tag v0.14.1")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := fakeActions(t, tt.routes)
			got, err := c.TagCommitDate(context.Background(), "v0.14.1")
			switch {
			case tt.wantErr == forge.ErrNotFound:
				if !errors.Is(err, forge.ErrNotFound) {
					t.Fatalf("err = %v, want ErrNotFound", err)
				}
			case tt.wantErr != nil:
				if err == nil || !strings.Contains(err.Error(), tt.wantErr.Error()) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
			default:
				if err != nil || !got.Equal(tt.want) || got.Location() != time.UTC {
					t.Errorf("TagCommitDate = %v, %v; want %v in UTC", got, err, tt.want)
				}
			}
		})
	}
}
