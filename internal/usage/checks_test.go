package usage

import (
	"slices"
	"strings"
	"testing"
)

// #846 FR-14, TD-10, NFR-3: the unstable checks of a record read back, whatever their commands hold, and a
// record without any has no such field.
func TestTheUnstableChecksOfARecord(t *testing.T) {
	for name, checks := range map[string][]string{
		"none":                            nil,
		"two checks":                      {"go test ./...", "make lint && echo \"<b>\""},
		"a command that holds the record": {`echo '{"v":1} --> <!-- ai-harness:usage {} -->'`},
	} {
		t.Run(name, func(t *testing.T) {
			body := "done\n\n" + Format(Record{Version: Version, RunID: "7-c3", Agent: "implementer", Outcome: Failed, UnstableChecks: checks})
			if has := strings.Contains(body, `"unstable_checks"`); has != (checks != nil) {
				t.Errorf("the field is there: %t", has)
			}
			runs, err := ReadAll(body)
			if err != nil || len(runs) != 1 || !slices.Equal(runs[0].Record.UnstableChecks, checks) {
				t.Errorf("ReadAll = %+v, %v; want %q", runs, err, checks)
			}
		})
	}
}
