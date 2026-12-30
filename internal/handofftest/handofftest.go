// Package handofftest is what a test calls when the CI change it checks is missing. A change under
// .gitea/ or .github/ reaches a branch through `/ai apply-ci` only (D13), so until then such a test has
// nothing to check. For tests only, as internal/claudeit is.
package handofftest

import (
	"os"
	"testing"
)

// Missing ends a test whose CI change is not in the checkout: what says what is missing, and ticket is
// the issue whose CI handoff holds it. It skips the test, except in CI on a push to main, where the pull
// request was merged without its handoff: there it fails the test.
func Missing(t testing.TB, ticket int, what string) {
	t.Helper()
	if pushToMain() {
		t.Fatalf("%s: the CI handoff of #%d was not applied before the merge. Apply the change in a pull request, or remove this test when the change is no longer wanted", what, ticket)
		return
	}
	t.Skipf("%s yet: apply the CI handoff of #%d", what, ticket)
}

// pushToMain says whether the test runs in CI on a push to main. It needs both variables: a job started
// by a comment or by hand can have main as its ref too. Read them with os.Getenv during the test: go
// test then keys its cached results on them, so a push to main never reuses a result that skipped.
func pushToMain() bool {
	return os.Getenv("GITHUB_EVENT_NAME") == "push" && os.Getenv("GITHUB_REF") == "refs/heads/main"
}
