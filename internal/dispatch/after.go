package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// afterLine matches the `After:` line of a part, bullets and bold ignored: the titles of the other
// parts of the same split that this part comes after, separated by `;`, or `none` (A-2).
var afterLine = regexp.MustCompile(`(?mi)^[ \t]*(?:[-*][ \t]+)?\**After\**:\**[ \t]*(.*)$`)

// partAfter reads the last `After:` line of a part, whoever wrote it (A-6): the titles it names,
// trimmed, without empty items and each once (EC-4). ok is false when the part has no such line or
// the line is empty; `none` names no title.
func partAfter(body string) (titles []string, ok bool) {
	ms := afterLine.FindAllStringSubmatch(body, -1)
	if len(ms) == 0 {
		return nil, false
	}
	value := strings.TrimSpace(ms[len(ms)-1][1])
	if value == "" {
		return nil, false
	}
	if strings.EqualFold(strings.TrimSuffix(value, "."), "none") {
		return nil, true
	}
	seen := map[string]bool{}
	for _, item := range strings.Split(value, ";") {
		if t := strings.TrimSpace(item); t != "" && !seen[t] {
			seen[t] = true
			titles = append(titles, t)
		}
	}
	return titles, true
}

// splitOrder reads the `After:` lines of a split. after[i] holds the indexes of the parts that part i
// comes after. faults says, for a person or an agent, each title that is not another part of the
// split and each cycle (a part that names itself included). With required, a part with no `After:`
// line is a fault too; without, it is read as `none` (EC-3).
func splitOrder(parts []subticket, required bool) (after [][]int, faults []string) {
	index := map[string]int{}
	for i, p := range parts {
		if _, dup := index[p.Title]; !dup {
			index[p.Title] = i
		}
	}
	after = make([][]int, len(parts))
	for i, p := range parts {
		titles, ok := partAfter(p.Body)
		if !ok && required {
			faults = append(faults, fmt.Sprintf("Sub-ticket %d (%q) has no `After:` line: end it with `After:` and the exact titles of the parts of this split it comes after, separated by `;`, or `none`.", i+1, p.Title))
		}
		for _, t := range titles {
			j, known := index[t]
			if !known {
				faults = append(faults, fmt.Sprintf("The part %q names %q on its `After:` line, which is not the title of another part of this split.", p.Title, t))
				continue
			}
			after[i] = append(after[i], j)
		}
	}
	for _, c := range cycles(after) {
		names := make([]string, 0, len(c)+1)
		for _, i := range append(c, c[0]) {
			names = append(names, fmt.Sprintf("%q", parts[i].Title))
		}
		if len(c) == 1 {
			faults = append(faults, fmt.Sprintf("The part %s names itself on its `After:` line.", names[0]))
			continue
		}
		faults = append(faults, fmt.Sprintf("The `After:` lines of the parts %s form a cycle.", strings.Join(names, " → ")))
	}
	return after, faults
}

// cycles returns the cycles of a graph given as the edges of each node, each once, as the nodes along
// it. It walks the nodes in order, so the result is stable.
func cycles(edges [][]int) [][]int {
	const (
		unseen = iota
		onPath
		done
	)
	state := make([]int, len(edges))
	var path []int
	var out [][]int
	var walk func(n int)
	walk = func(n int) {
		state[n] = onPath
		path = append(path, n)
		for _, m := range edges[n] {
			switch state[m] {
			case unseen:
				walk(m)
			case onPath:
				for k := len(path) - 1; k >= 0; k-- {
					if path[k] == m {
						out = append(out, append([]int(nil), path[k:]...))
						break
					}
				}
			}
		}
		path = path[:len(path)-1]
		state[n] = done
	}
	for n := range edges {
		if state[n] == unseen {
			walk(n)
		}
	}
	return out
}

// orderStop is the reply of an approval refused for its `After:` lines (FR-6): nothing was created.
func orderStop(faults []string, column string) string {
	var b strings.Builder
	b.WriteString("❌ Not approved: the `After:` lines of the split are wrong.\n\n")
	for _, f := range faults {
		b.WriteString("- " + f + "\n")
	}
	fmt.Fprintf(&b, "\nAn `After:` line lists the exact titles of the other parts of this split that the part comes after, separated by `;`, or `none`, and the lines form no cycle. Nothing was created, and the ticket stays in **%s**. Edit the lines in the description, then comment `/ai approve` again.", column)
	return b.String()
}

// blockPartsByOrder marks each part as blocked by each part its `After:` line names (FR-7). The
// platform adds a dependency once (Issues.AddBlockedBy), so a second approval adds only what is
// missing and removes nothing (FR-8). A refusal does not fail the split (NFR-3): it is logged, and
// the dependencies that were not recorded are returned, as "#part after #blocker".
func (s *Service) blockPartsByOrder(ctx context.Context, parent int64, parts []forge.Issue, after [][]int) []string {
	var refused []string
	for i, deps := range after {
		if i >= len(parts) {
			break
		}
		for _, j := range deps {
			part, blocker := parts[i].Number, parts[j].Number
			if err := s.T.AddBlockedBy(ctx, part, blocker); err != nil {
				s.Log.Warn("part dependency not recorded", "issue", parent, "part", part, "blocker", blocker, "error", err)
				refused = append(refused, fmt.Sprintf("#%d after #%d", part, blocker))
				continue
			}
			s.Log.Info("part dependency recorded", "issue", parent, "part", part, "blocker", blocker)
		}
	}
	return refused
}
