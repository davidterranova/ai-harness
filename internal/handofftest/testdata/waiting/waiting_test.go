// Package waiting holds a test that waits for a CI handoff. TestPushToMainReusesNoCachedSkip runs it
// with a go test of its own; ./... leaves testdata out.
package waiting

import (
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/handofftest"
)

func TestWaiting(t *testing.T) {
	handofftest.Missing(t, 123, "ci.yaml has no such job")
}
