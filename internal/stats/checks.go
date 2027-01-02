package stats

import (
	"fmt"
	"strconv"
	"strings"
)

// NoUnstableChecks is the Unstable checks section of a period in which no check was unstable.
const NoUnstableChecks = "No check was unstable in a run of the period. Only runs of an engine that runs a failed check a second time, from the release that added it on, can record one."

// checkTable is the table of the unstable checks.
const checkTable = "check"

// withChecks tells whether the selection by shows the unstable checks.
func withChecks(by string) bool { return by == "" || by == checkTable }

func checksMarkdown(b *strings.Builder, server, repo string, checks []Problem) {
	b.WriteString("\n## Unstable checks\n\nThe project checks that failed, then passed when the engine ran them again on the same files, in the runs of the period. A run counts once for each check.\n\n")
	if len(checks) == 0 {
		b.WriteString(NoUnstableChecks + "\n")
		return
	}
	b.WriteString("| Check | Runs | Agents | Recorded in |\n|---|---|---|---|\n")
	for _, c := range checks {
		fmt.Fprintf(b, "| %s |\n", c.Cells(server, repo))
	}
}

type checkJSON struct {
	Check  string   `json:"check"`
	Runs   int      `json:"runs"`
	Agents []string `json:"agents"`
	Links  []string `json:"links"`
}

func checksJSON(server, repo string, checks []Problem) *[]checkJSON {
	out := make([]checkJSON, 0, len(checks))
	for _, c := range checks {
		out = append(out, checkJSON{Check: c.Text, Runs: c.Runs, Agents: c.Agents, Links: c.Links(server, repo)})
	}
	return &out
}

func checksCSV(server, repo string, checks []Problem) [][]string {
	out := [][]string{{"table", "check", "runs", "agents", "links"}}
	for _, c := range checks {
		out = append(out, []string{"unstable_checks", c.Text, strconv.Itoa(c.Runs), strings.Join(c.Agents, " "), strings.Join(c.Links(server, repo), " ")})
	}
	return out
}
