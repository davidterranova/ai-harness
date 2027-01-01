package stats

import (
	"context"
	"encoding/csv"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// refusal is the comment of an implementer run refused at the budget.
const refusal = "💸 **Ticket budget reached**: so the `implementer` agent did not start.\n\n<!-- ai-harness:run agent=implementer entry=1 round=1 -->"

// timed is the record of run id for ticket 4, ended at end after the given seconds.
func timed(id string, end time.Time, seconds float64) usage.Record {
	r := rec(id, 4, end, 1)
	r.DurationS = seconds
	return r
}

// failedRun is r, failed with the given cause.
func failedRun(r usage.Record, cause usage.Cause) usage.Record {
	r.Outcome, r.Cause = usage.Failed, cause
	return r
}

// resumedRun is r as the n-th resumed segment of its run.
func resumedRun(r usage.Record, n int) usage.Record {
	r.RunID, r.Resume = fmt.Sprintf("%s-r%d", r.RunID, n), "turn_limit"
	return r
}

// collectReport reads the runs of the last hour from mem.
func collectReport(t *testing.T, mem *forge.Memory, now time.Time) Report {
	t.Helper()
	tickets, err := Collect(context.Background(), mem, "ai-bot", budgets{}, now.Add(-time.Hour), discard)
	if err != nil {
		t.Fatal(err)
	}
	return Aggregate(tickets, now.Add(-time.Hour), now.Add(time.Hour))
}

// figures are the durations of a row.
type figures struct {
	seconds       float64
	runs, without int
}

// TestDurations: the records' seconds add up on the ticket over its whole life, and on the agent,
// workflow and week rows over the period, and each run with missing time counts once beside them (#798
// AC-1 to AC-3, AC-10, AC-11, AC-16, AC-20, AC-22).
func TestDurations(t *testing.T) {
	now := time.Now().UTC()
	const footerRun = "✅ done\n\n<sub>implementer · m · 9 turns · 2m · 1 in / 2 out tokens · ~$0.12 · [run](https://git/run/1)</sub>"
	comments := func(bodies ...string) func(*testing.T, *forge.Memory) {
		return func(_ *testing.T, mem *forge.Memory) {
			mem.AddIssue(4, true)
			for _, b := range bodies {
				mem.AddComment(4, "ai-bot", b)
			}
		}
	}
	deferred := failedRun(timed("r1", now, 120), "")
	deferred.DeferredUntil = now.Add(time.Hour)
	stopped := failedRun(timed("r3", now, 600), usage.CauseTimeout)
	stoppedSegment := failedRun(resumedRun(timed("r3", now, 0), 1), usage.CauseTimeout)
	tests := []struct {
		name   string
		setup  func(*testing.T, *forge.Memory)
		ticket figures
		total  figures // on the agent, workflow and week rows
	}{
		{"a resumed segment (AC-1)", comments(report(timed("r1", now, 600)) + "\n" + usage.Format(resumedRun(timed("r1", now, 300), 1))),
			figures{900, 1, 0}, figures{900, 1, 0}},
		{"a run before the period (AC-2)", comments(report(timed("r1", now, 60)), report(timed("r2", now.Add(-48*time.Hour), 90))),
			figures{150, 2, 0}, figures{60, 1, 0}},
		{"a run without a record (AC-3)", comments(report(timed("r1", now, 60)), footerRun),
			figures{60, 2, 1}, figures{60, 2, 1}},
		{"a malformed record", comments(footerRun + "\n<!-- ai-harness:usage {nope} -->"),
			figures{0, 1, 1}, figures{0, 1, 1}},
		{"a ticket not found (AC-10)", func(t *testing.T, mem *forge.Memory) {
			pr, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Title: "x", Head: "ai/4-x", Base: "main"})
			if err != nil {
				t.Fatal(err)
			}
			mem.AddComment(pr.Number, "ai-bot", report(timed("r1", now, 60)))
		}, figures{60, 1, 0}, figures{60, 1, 0}},
		{"a refusal (AC-11)", comments(report(timed("r1", now, 60)), refusal),
			figures{60, 1, 0}, figures{60, 1, 0}},
		{"a deferred run (AC-16)", comments("deferred\n\n" + usage.Format(deferred)),
			figures{120, 1, 0}, figures{120, 1, 0}},
		{"runs stopped by their timeout (AC-20)", comments(report(timed("r1", now, 60)), report(failedRun(timed("r2", now, 0), usage.CauseTimeout)),
			report(stopped)+"\n"+usage.Format(stoppedSegment)),
			figures{660, 3, 2}, figures{660, 3, 2}},
		{"a stalled run (#813 AC-9)", comments(report(failedRun(timed("r1", now, 30), usage.CauseStalled))),
			figures{30, 1, 1}, figures{30, 1, 1}},
		{"a run stopped by the job's deadline", comments(report(failedRun(timed("r1", now, 30), usage.CauseJobDeadline))),
			figures{30, 1, 1}, figures{30, 1, 1}},
		{"a segment of 0 seconds", comments(report(timed("r1", now, 600)) + "\n" + usage.Format(resumedRun(timed("r1", now, 0), 1))),
			figures{600, 1, 1}, figures{600, 1, 1}},
		{"a segment of 0 seconds read before the run's own record", comments(report(resumedRun(timed("r1", now, 0), 1)), report(timed("r1", now, 600))),
			figures{600, 1, 1}, figures{600, 1, 1}},
		{"an own record of 0 seconds read after a segment", comments(report(resumedRun(timed("r1", now, 600), 1)), report(timed("r1", now, 0))),
			figures{600, 1, 1}, figures{600, 1, 1}},
		{"a segment of 0 seconds before the period", comments(report(timed("r1", now, 600)), report(resumedRun(timed("r1", now.Add(-48*time.Hour), 0), 1))),
			figures{600, 1, 1}, figures{600, 1, 1}},
		{"a run that could not start (AC-22)", comments(report(failedRun(timed("r1", now, 0), usage.CauseCannotStart))),
			figures{0, 1, 0}, figures{0, 1, 0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			tt.setup(t, mem)
			r := collectReport(t, mem, now)
			if len(r.Tickets) != 1 {
				t.Fatalf("rows %+v, want one", r.Tickets)
			}
			row := r.Tickets[0]
			if got := (figures{row.DurationS, row.Runs, row.RunsWithoutDuration}); got != tt.ticket {
				t.Errorf("ticket %+v, want %+v", got, tt.ticket)
			}
			for name, totals := range map[string][]Total{"agent": r.ByAgent, "workflow": r.ByWorkflow, "week": r.ByWeek} {
				if len(totals) != 1 {
					t.Fatalf("by %s: %+v, want one row", name, totals)
				}
				if got := (figures{totals[0].DurationS, totals[0].Runs, totals[0].RunsWithoutDuration}); got != tt.total {
					t.Errorf("by %s %+v, want %+v", name, got, tt.total)
				}
			}
			for _, m := range r.ByModel {
				if m.DurationS != 0 || m.RunsWithoutDuration != 0 {
					t.Errorf("by model %+v, want no duration", m)
				}
			}
		})
	}
}

// ticketCells is the first tickets row in CSV, by column.
func ticketCells(t *testing.T, r Report) map[string]string {
	t.Helper()
	rd := csv.NewReader(strings.NewReader(write(t, r, "ticket", "csv")))
	rd.FieldsPerRecord = -1
	records, err := rd.ReadAll()
	if err != nil || len(records) < 2 || len(records[0]) != len(records[1]) {
		t.Fatalf("csv %v (%v), want a header and a row as long", records, err)
	}
	out := map[string]string{}
	for i, name := range records[0] {
		out[name] = records[1][i]
	}
	return out
}

// TestTicketDates: the opening and closing dates and the time between them are the platform's, in UTC,
// with the same values in JSON and CSV, null and empty when missing (#798 AC-4 to AC-6, AC-8 to AC-10,
// AC-15).
func TestTicketDates(t *testing.T) {
	now := time.Now().UTC()
	cet := time.FixedZone("CET", 3600)
	opened, closed := time.Date(2026, 12, 1, 10, 0, 0, 0, cet), time.Date(2026, 12, 1, 12, 0, 0, 0, cet)
	tests := []struct {
		name                    string
		setup                   func(*forge.Memory)
		opened, closed, toClose any // as decoded from the JSON, nil for null
	}{
		{"open (AC-4)", func(mem *forge.Memory) { mem.SetOpened(4, opened) }, "2026-12-01T09:00:00Z", nil, nil},
		{"closed after two hours (AC-5, AC-6)", func(mem *forge.Memory) {
			mem.SetOpened(4, opened)
			mem.SetClosed(4, closed)
		}, "2026-12-01T09:00:00Z", "2026-12-01T11:00:00Z", 7200.0},
		{"fractions of a second, left out as in the dates", func(mem *forge.Memory) {
			mem.SetOpened(4, opened.Add(900*time.Millisecond))
			mem.SetClosed(4, closed.Add(100*time.Millisecond))
		}, "2026-12-01T09:00:00Z", "2026-12-01T11:00:00Z", 7200.0},
		{"reopened (AC-8)", func(mem *forge.Memory) {
			mem.SetOpened(4, opened)
			mem.SetClosed(4, closed)
			mem.SetOpen(4, true)
		}, "2026-12-01T09:00:00Z", nil, nil},
		{"closed twice (AC-9)", func(mem *forge.Memory) {
			mem.SetOpened(4, opened)
			mem.SetClosed(4, closed)
			mem.SetOpen(4, true)
			mem.SetClosed(4, closed.Add(time.Hour))
		}, "2026-12-01T09:00:00Z", "2026-12-01T12:00:00Z", 10800.0},
		{"closed without a closing date (AC-15)", func(mem *forge.Memory) {
			mem.SetOpened(4, opened)
			mem.SetClosed(4, time.Time{})
		}, "2026-12-01T09:00:00Z", nil, nil},
		{"closed without an opening date", func(mem *forge.Memory) {
			mem.SetOpened(4, time.Time{})
			mem.SetClosed(4, closed)
		}, nil, "2026-12-01T11:00:00Z", nil},
		{"not found (AC-10)", nil, nil, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			on := int64(4)
			if tt.setup != nil {
				mem.AddIssue(4, true)
				tt.setup(mem)
			} else { // #4 is gone: its run is on its pull request
				pr, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Title: "x", Head: "ai/4-x", Base: "main"})
				if err != nil {
					t.Fatal(err)
				}
				on = pr.Number
			}
			mem.AddComment(on, "ai-bot", report(timed("r1", now, 60)))
			r := collectReport(t, mem, now)
			tables, _ := decodeJSON(t, write(t, r, "ticket", "json"))
			js, cells := tables["tickets"][0], ticketCells(t, r)
			for column, want := range map[string]any{"opened_at": tt.opened, "closed_at": tt.closed, "time_to_close_s": tt.toClose} {
				if got, ok := js[column]; !ok || got != want {
					t.Errorf("json %s = %v (present %t), want %v", column, got, ok, want)
				}
				cell := ""
				if want != nil {
					cell = fmt.Sprint(want)
				}
				if cells[column] != cell {
					t.Errorf("csv %s = %q, want %q", column, cells[column], cell)
				}
			}
		})
	}
}

// TestAPullRequestOfItsOwnHasItsDates: the row of a pull request linked to no ticket gets its opening
// and closing dates, as a ticket's does (#798 A-8).
func TestAPullRequestOfItsOwnHasItsDates(t *testing.T) {
	now := time.Now().UTC()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	pr, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Title: "Bump", Head: "deps/bump", Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	mem.SetOpened(pr.Number, now.Add(-time.Hour))
	mem.SetClosed(pr.Number, now)
	r := rec("r1", 0, now, 1)
	mem.AddComment(pr.Number, "ai-bot", report(r))
	rows := collectReport(t, mem, now).Tickets
	if len(rows) != 1 || !rows[0].Pull {
		t.Fatalf("rows %+v, want the pull request", rows)
	}
	if d, ok := rows[0].TimeToClose(); !ok || d != time.Hour {
		t.Errorf("time to close %s (%t), want 1h", d, ok)
	}
}

// TestTicketCauses: a ticket's failed runs count by cause over its whole life, each once, under the keys
// of the outcomes, in JSON and CSV (#798 AC-7, AC-12, AC-16).
func TestTicketCauses(t *testing.T) {
	now := time.Now().UTC()
	before := now.Add(-48 * time.Hour)
	deferred := failedRun(timed("r1", now, 120), "")
	deferred.DeferredUntil = now.Add(time.Hour)
	checks := failedRun(timed("r3", now, 60), usage.CauseChecks)
	tests := []struct {
		name     string
		comments []string
		failed   int
		want     map[string]int // the causes that are not 0
	}{
		{"several causes (AC-7)", []string{
			report(failedRun(timed("r1", now, 60), usage.CauseTurnLimit)),
			report(failedRun(timed("r2", before, 60), usage.CauseTurnLimit)),
			report(checks) + "\n" + usage.Format(resumedRun(checks, 1)),
			report(failedRun(timed("r4", now, 60), "")),
			"🧹 **This run never reported**\n\n<!-- ai-harness:run agent=implementer entry=1 round=1 -->",
			report(timed("r5", now, 60)),
		}, 5, map[string]int{"turn_limit": 2, "checks": 1, OlderEngine: 1, NeverReported: 1}},
		{"a stall (#813 AC-9)", []string{report(failedRun(timed("r1", now, 0), usage.CauseStalled))}, 1, map[string]int{"stalled": 1}},
		{"a refusal only (AC-12)", []string{refusal}, 0, nil},
		{"a deferred run only (AC-16)", []string{"deferred\n\n" + usage.Format(deferred)}, 0, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(4, true)
			for _, c := range tt.comments {
				mem.AddComment(4, "ai-bot", c)
			}
			r := collectReport(t, mem, now)
			if len(r.Tickets) != 1 || r.Tickets[0].Failed != tt.failed {
				t.Fatalf("rows %+v, want one with %d failed runs", r.Tickets, tt.failed)
			}
			tables, all := decodeJSON(t, write(t, r, "", "json"))
			got := tables["tickets"][0]["failed_by_cause"].(map[string]any)
			outcome := all["outcomes"].(map[string]any)["total"].(map[string]any)["failed_by_cause"].(map[string]any)
			want, sum := map[string]any{}, 0.0
			for k := range outcome {
				want[k] = float64(tt.want[k])
			}
			for _, n := range got {
				sum += n.(float64)
			}
			if !reflect.DeepEqual(got, want) || sum != float64(tt.failed) {
				t.Errorf("causes %v adding up to %v, want %v adding up to %d", got, sum, want, tt.failed)
			}
			cells := ticketCells(t, r)
			for column, key := range map[string]string{"failed_turn_limit": "turn_limit", "failed_timeout": "timeout", "failed_job_deadline": "job_deadline",
				"failed_checks": "checks", "failed_report": "report", "failed_cannot_start": "cannot_start", "failed_other": "other",
				"failed_not_recorded": NotRecorded, "failed_older_engine": OlderEngine, "failed_never_reported": NeverReported, "failed_memory": "memory", "failed_stalled": "stalled"} {
				if _, ok := got[key]; !ok || cells[column] != strconv.Itoa(tt.want[key]) {
					t.Errorf("csv %s = %q, json key %q present %t; want %d", column, cells[column], key, ok, tt.want[key])
				}
			}
		})
	}
}

// TestTheMarkdownHasNoDurations: durations, dates and causes leave the Markdown as it was (#798 AC-18).
func TestTheMarkdownHasNoDurations(t *testing.T) {
	r := sample()
	want := write(t, r, "", "md")
	for _, rows := range [][]TicketRow{r.Tickets, r.OverBudget} {
		for i := range rows {
			rows[i].DurationS, rows[i].RunsWithoutDuration = 12.5, 1
			rows[i].OpenedAt, rows[i].ClosedAt = from, to
			rows[i].FailedByCause = map[string]int{"checks": 1}
			rows[i].Memory = Memory{PeakBytes: new(int64), LimitBytes: new(int64), Scope: "job", PressureS: new(float64)}
		}
	}
	for _, rows := range [][]Total{r.ByAgent, r.ByWorkflow, r.ByWeek} {
		for i := range rows {
			rows[i].DurationS, rows[i].RunsWithoutDuration = 12.5, 1
		}
	}
	if got := write(t, r, "", "md"); got != want {
		t.Errorf("md changed:\n%s\nwant\n%s", got, want)
	}
	// The other formats hold them, unrounded, so the report compared does have them.
	js, _ := decodeJSON(t, write(t, r, "", "json"))
	if js["over_budget"][0]["duration_s"] != 12.5 || js["by_week"][0]["duration_s"] != 12.5 {
		t.Errorf("json over_budget %v, by_week %v; want 12.5 seconds", js["over_budget"][0], js["by_week"][0])
	}
	if cells := ticketCells(t, r); cells["duration_s"] != "12.5" || cells["runs_without_duration"] != "1" {
		t.Errorf("csv %v, want 12.5 seconds and 1 run without", cells)
	}
}
