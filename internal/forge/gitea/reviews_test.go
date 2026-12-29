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

// AC-8 of #693: Gitea lists a dismissed review with its state unchanged, and the port leaves it out.
func TestListReviewsLeavesOutTheDismissed(t *testing.T) {
	c, _ := newGiteaFake(t, map[string]func(http.ResponseWriter){
		"GET /pulls/3/reviews": jsonReply(http.StatusOK, `[{"id":1,"state":"REQUEST_CHANGES","dismissed":true,"user":{"login":"a"}},{"id":2,"state":"PENDING","user":{"login":"a"}},{"id":3,"state":"REQUEST_CHANGES","dismissed":false,"user":{"login":"b"}}]`),
	})
	reviews, err := c.ListReviews(context.Background(), 3)
	if err != nil || len(reviews) != 1 || reviews[0].ID != 3 {
		t.Errorf("reviews = %+v, %v; want review 3 only", reviews, err)
	}
}
