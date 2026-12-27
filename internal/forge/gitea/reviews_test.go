package gitea

import (
	"context"
	"net/http"
	"testing"
)

// The commit a review was submitted on comes from commit_id, "" when the platform gives none (#628).
func TestListReviewsReadsTheCommit(t *testing.T) {
	c, _ := newGiteaFake(t, map[string]func(http.ResponseWriter){
		"GET /pulls/3/reviews": jsonReply(http.StatusOK, `[{"id":1,"state":"REQUEST_CHANGES","commit_id":"c0ffee","user":{"login":"a"}},{"id":2,"state":"COMMENT","user":{"login":"b"}}]`),
	})
	reviews, err := c.ListReviews(context.Background(), 3)
	if err != nil || len(reviews) != 2 {
		t.Fatalf("reviews = %+v, %v", reviews, err)
	}
	if reviews[0].Commit != "c0ffee" || reviews[1].Commit != "" {
		t.Errorf("commits = %q, %q; want c0ffee and none", reviews[0].Commit, reviews[1].Commit)
	}
}
