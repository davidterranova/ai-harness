package onboard

import (
	"os"
	"strings"
	"testing"
)

// The store of mock-ups is configured by variables and secrets the board-sync job gives to the two
// commands that clean it up, in the rendered workflow and in this repository's own.
func TestBoardSyncPassesTheMockStoreSettings(t *testing.T) {
	for _, p := range []string{"templates/harness.yaml.tmpl", "../../.gitea/workflows/harness.yaml"} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range []string{
			"HARNESS_MOCKS_ENDPOINT: ${{ vars.HARNESS_MOCKS_ENDPOINT }}",
			"HARNESS_MOCKS_BUCKET: ${{ vars.HARNESS_MOCKS_BUCKET }}",
			"HARNESS_MOCKS_PUBLIC_URL: ${{ vars.HARNESS_MOCKS_PUBLIC_URL }}",
			"HARNESS_MOCKS_ACCESS_KEY: ${{ secrets.HARNESS_MOCKS_ACCESS_KEY }}",
			"HARNESS_MOCKS_SECRET_KEY: ${{ secrets.HARNESS_MOCKS_SECRET_KEY }}",
		} {
			if n := strings.Count(string(b), line); n != 2 {
				t.Errorf("%s holds %q %d times, want on the sync and the reconcile steps", p, line, n)
			}
		}
	}
}
