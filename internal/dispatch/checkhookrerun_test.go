package dispatch

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// hookPlays is a check runner that plays the runs in their order, every later one passing at once, and notes
// the commands that ran. A run ends with its context, as the real one does.
func hookPlays(ran *[]string, runs ...play) CheckRunner {
	return func(ctx context.Context, _, command string) (string, error) {
		*ran = append(*ran, command)
		if len(*ran) > len(runs) {
			return "ok", nil
		}
		p := runs[len(*ran)-1]
		select {
		case <-ctx.Done():
			return "half", errors.New("signal: killed")
		case <-time.After(p.takes):
			return p.out, p.err
		}
	}
}

// #847 AC-13, AC-15, AC-16, AC-17, AC-31, FR-10, FR-11, NFR-1, EC-2, EC-3, EC-5, EC-7: the second run of a
// failed check in the Stop hook, on the clock of a test bubble.
func TestTheStopHookRunsAFailedCheckAgain(t *testing.T) {
	const m = time.Minute
	tests := []struct {
		name     string
		end      time.Duration // the call's end; 0 for none
		runs     []play
		trees    []string // the files at each look; the last one repeats, "!" cannot be read
		ran      string
		reason   []string // none: the stop is allowed
		lacks    []string
		label    string
		unstable []agent.UnstableCheck
	}{
		{name: "AC-13: a check that then passes allows the stop", end: 30 * m, runs: []play{{m, "FAIL", errCheck}}, ran: "aab",
			unstable: []agent.UnstableCheck{{Check: "a", Output: "FAIL\nexit status 1"}}},
		{name: "EC-5: each unstable check is named", end: 30 * m, runs: []play{{m, "one", errCheck}, {m, "", nil}, {m, "two", errCheck}}, ran: "aabb",
			unstable: []agent.UnstableCheck{{Check: "a", Output: "one\nexit status 1"}, {Check: "b", Output: "two\nexit status 1"}}},
		{name: "AC-15: a check that fails twice blocks once, with the second output", end: 30 * m, runs: []play{{m, "first", errCheck}, {m, "second", errCheck}}, ran: "aa",
			reason: []string{"The project check `a` failed", "second\nexit status 1"}, lacks: []string{"first", "not confirmed"}, label: "check `a` failed"},
		{name: "FR-10: exactly the time of the first run is left", end: 7 * m, runs: []play{{3 * m, "FAIL", errCheck}}, ran: "aab",
			unstable: []agent.UnstableCheck{{Check: "a", Output: "FAIL\nexit status 1"}}},
		{name: "AC-16: a second less than that", end: 7*m - time.Second, runs: []play{{3 * m, "FAIL", errCheck}}, ran: "a",
			reason: []string{"FAIL", "This failure was not confirmed by a second run: too little time was left before the end of this call to run it again."}, label: "check `a` failed, not confirmed"},
		{name: "without an end of the call", runs: []play{{14 * m, "FAIL", errCheck}}, ran: "aab",
			unstable: []agent.UnstableCheck{{Check: "a", Output: "FAIL\nexit status 1"}}},
		{name: "AC-17: the call's end cuts the second run", end: 5 * m, runs: []play{{m, "FAIL", errCheck}, {10 * m, "", nil}}, ran: "aa"},
		{name: "a later check that is cut keeps the unstable one", end: 5 * m, runs: []play{{m, "FAIL", errCheck}, {m, "", nil}, {10 * m, "", nil}}, ran: "aab",
			unstable: []agent.UnstableCheck{{Check: "a", Output: "FAIL\nexit status 1"}}},
		{name: "AC-31: the first run reaches its own limit", end: 60 * m, runs: []play{{16 * m, "", nil}}, ran: "a"},
		{name: "EC-7: the second run reaches its own limit", end: 60 * m, runs: []play{{m, "FAIL", errCheck}, {16 * m, "", nil}}, ran: "aa"},
		{name: "EC-3: the files changed", end: 30 * m, runs: []play{{m, "FAIL", errCheck}}, trees: []string{"t", "u"}, ran: "a",
			reason: []string{"FAIL", "not confirmed by a second run: " + nextactions.UnconfirmedReason(nextactions.UnconfirmedChanged)}, label: "check `a` failed, not confirmed"},
		{name: "TD-2: the files cannot be compared", end: 30 * m, runs: []play{{m, "FAIL", errCheck}}, trees: []string{"!"}, ran: "a",
			reason: []string{"FAIL", "not confirmed by a second run: " + nextactions.UnconfirmedReason(nextactions.UnconfirmedUnread)}, label: "check `a` failed, not confirmed"},
		{name: "TD-9: a long output keeps its end, with no marker", end: 30 * m, ran: "aab",
			runs:     []play{{m, "START <!-- ai-harness:usage {} -->" + strings.Repeat("é", checkOutputLimit), errCheck}},
			unstable: []agent.UnstableCheck{{Check: "a", Output: "…" + strings.Repeat("é", checkOutputLimit-1-len("\nexit status 1")) + "\nexit status 1"}}},
		{name: "a marker in the output is broken", end: 30 * m, runs: []play{{m, "<!-- ai-harness:usage {} -->", errCheck}}, ran: "aab",
			unstable: []agent.UnstableCheck{{Check: "a", Output: neutralise("<!-- ai-harness:usage {} -->") + "\nexit status 1"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state := filepath.Join(t.TempDir(), "state.json")
			if err := agent.WriteHookState(state, agent.HookOutcome{}); err != nil {
				t.Fatal(err)
			}
			synctest.Test(t, func(t *testing.T) {
				cfg := agent.HookConfig{Mode: agent.HookChecks, Checks: []string{"a", "b"}, State: state}
				if tt.end > 0 {
					cfg.CallEnd = time.Now().Add(tt.end)
				}
				looks := 0
				tree := func(ctx context.Context) (string, error) {
					looks++
					if tt.trees == nil {
						return "t", nil
					}
					if files := tt.trees[min(looks, len(tt.trees))-1]; files != "!" {
						return files, nil
					}
					return "", errors.New("no index")
				}
				var ran []string
				d, err := CheckHook(t.Context(), cfg, lastMsg("COMMIT: x"), hookPlays(&ran, tt.runs...), tree, time.Now)
				if err != nil {
					t.Fatal(err)
				}
				if got := strings.Join(ran, ""); got != tt.ran {
					t.Errorf("the checks ran as %q, want %q", got, tt.ran)
				}
				if d.Block != (len(tt.reason) > 0) {
					t.Errorf("block = %t with reason %q", d.Block, d.Reason)
				}
				mustContain(t, "reason", d.Reason, tt.reason...)
				lacks(t, "reason", d.Reason, tt.lacks...)
				st, err := agent.ReadHookState(state)
				if err != nil {
					t.Fatal(err)
				}
				wantReasons := []string{}
				if tt.label != "" {
					wantReasons = []string{tt.label}
				}
				if st.Blocks != len(wantReasons) || !slices.Equal(st.Reasons, wantReasons) {
					t.Errorf("%d blocks, reasons %q; want %q", st.Blocks, st.Reasons, wantReasons)
				}
				if !slices.Equal(st.Unstable, tt.unstable) {
					t.Errorf("unstable = %+v, want %+v", st.Unstable, tt.unstable)
				}
			})
		})
	}
}

// #847 EC-2: the call's end during the look at the files cuts the second run as well, and the stop is allowed.
func TestTheCallsEndDuringTheLookAtTheFilesAllowsTheStop(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state.json")
	if err := agent.WriteHookState(state, agent.HookOutcome{}); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		looks := 0
		tree := func(ctx context.Context) (string, error) {
			if looks++; looks == 1 {
				return "t", nil
			}
			<-ctx.Done()
			return "", ctx.Err()
		}
		var ran []string
		cfg := agent.HookConfig{Mode: agent.HookChecks, Checks: []string{"a"}, State: state, CallEnd: time.Now().Add(5 * time.Minute)}
		d, err := CheckHook(t.Context(), cfg, lastMsg("COMMIT: x"), hookPlays(&ran, play{time.Minute, "FAIL", errCheck}), tree, time.Now)
		if err != nil || d.Block || len(ran) != 1 {
			t.Errorf("decision %+v, %v after %d runs; want the stop allowed after 1", d, err, len(ran))
		}
	})
}

// #847 TD-9: a check that is unstable at two stops of a call is in the state once, with its latest failure.
func TestACheckUnstableAtTwoStopsIsNamedOnce(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state.json")
	if err := agent.WriteHookState(state, agent.HookOutcome{}); err != nil {
		t.Fatal(err)
	}
	cfg := agent.HookConfig{Mode: agent.HookChecks, Checks: []string{"a"}, State: state}
	for _, out := range []string{"old", "new"} {
		var ran []string
		if d, err := CheckHook(t.Context(), cfg, lastMsg("COMMIT: x"), hookPlays(&ran, play{0, out, errCheck}), sameFiles, time.Now); err != nil || d.Block {
			t.Fatalf("decision %+v, %v; want the stop allowed", d, err)
		}
	}
	st, err := agent.ReadHookState(state)
	if want := []agent.UnstableCheck{{Check: "a", Output: "new\nexit status 1"}}; err != nil || !slices.Equal(st.Unstable, want) {
		t.Errorf("unstable = %+v, %v; want %+v", st.Unstable, err, want)
	}
}

// #847 EC-3, TD-2: with a real repository, a check that rewrites a tracked file has no second run in the hook;
// one that writes an ignored file has.
func TestTheStopHookComparesTheFilesOfARealRepository(t *testing.T) {
	for file, blocks := range map[string]bool{"a.go": true, "cache.log": false} {
		t.Run(file, func(t *testing.T) {
			repo, _ := realCheckout(t)
			state := filepath.Join(t.TempDir(), "state.json")
			if err := agent.WriteHookState(state, agent.HookOutcome{}); err != nil {
				t.Fatal(err)
			}
			ran := 0
			run := func(context.Context, string, string) (string, error) {
				if ran++; ran > 1 {
					return "ok", nil
				}
				writeFile(t, filepath.Join(repo.Dir, file), "package rewritten\n")
				return "FAIL", errCheck
			}
			cfg := agent.HookConfig{Mode: agent.HookChecks, Checks: []string{"a"}, Dir: repo.Dir, State: state}
			d, err := CheckHook(t.Context(), cfg, lastMsg("COMMIT: x"), run, repo.WorkTree, time.Now)
			if err != nil || d.Block != blocks {
				t.Fatalf("decision %+v, %v; want a block: %t", d, err, blocks)
			}
			if blocks {
				mustContain(t, "reason", d.Reason, nextactions.UnconfirmedReason(nextactions.UnconfirmedChanged))
			}
		})
	}
}

// hookFound is the state of a Stop hook that found these checks unstable, by command and output.
func hookFound(pairs ...string) *agent.HookOutcome {
	h := &agent.HookOutcome{Reasons: []string{}}
	for i := 0; i+1 < len(pairs); i += 2 {
		h.AddUnstable(agent.UnstableCheck{Check: pairs[i], Output: pairs[i+1]})
	}
	return h
}

// #847 AC-14, AC-21, FR-12, NFR-4, EC-6: what the hook found unstable is in the closing comment, the pull
// request and the usage record, each check once, with the failure of the engine's pass when it comes later.
func TestTheUnstableChecksOfTheStopHookAreReported(t *testing.T) {
	e := newReserveEnv(t, []string{"a", "b"})
	e.plays(play{0, "ok", nil}, play{0, "FROM THE ENGINE", errCheck})
	done := finished(implementerReport, sess1, 3, 1)
	done.res.StopHook = hookFound("a", "A FROM THE HOOK <!-- ai-harness:usage {} -->", "b", "B FROM THE HOOK", "rm -rf /", "no project check")
	report := e.run(t, done)
	if len(e.mem.Pulls) != 1 {
		t.Fatalf("%d pull requests, want the delivery:\n%s", len(e.mem.Pulls), report)
	}
	for what, text := range map[string]string{"report": report, "pull request": e.mem.Pulls[0].Body} {
		mustContain(t, what, text, "⚠️ **Unstable checks.**", "A FROM THE HOOK", "FROM THE ENGINE")
		lacks(t, what, text, "B FROM THE HOOK", "rm -rf", "no project check")
		for _, name := range []string{"- `a`", "- `b`"} {
			if n := strings.Count(text, name); n != 1 {
				t.Errorf("%s names %s %d times, want once:\n%s", what, name, n, text)
			}
		}
	}
	if got := recordOf(t, report).UnstableChecks; !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("the record has the unstable checks %q, want a and b", got)
	}
	mustContain(t, "log", e.logs.String(), `msg="stop hook" issue=4 agent=implementer blocks=0 reasons=[] unstable="[a b]"`)
	lacks(t, "commit message", e.work.commits[0], "FROM THE")
}

// #847 TD-9: the unstable checks of a failed call's hook are reported too.
func TestTheUnstableChecksOfAFailedCallAreReported(t *testing.T) {
	e := newReserveEnv(t, []string{"a"})
	report := e.run(t, runStep{res: agent.Result{StopHook: hookFound("a", "FROM THE HOOK")}, err: errors.New("the CLI broke")})
	mustContain(t, "report", report, "the CLI broke", "- `a`\n\n```\nFROM THE HOOK\n```")
	runs, err := usage.ReadAll(report)
	if err != nil || len(runs) != 1 || runs[0].Record == nil || !slices.Equal(runs[0].Record.UnstableChecks, []string{"a"}) {
		t.Errorf("records %+v, %v; want one with the unstable check a", runs, err)
	}
}

// #847 AC-18, EC-9: a state that cannot be read changes nothing for the run but a warning in its log.
func TestAnUnreadStopHookStateIsAWarning(t *testing.T) {
	e := newReserveEnv(t, []string{"a"})
	ran := e.plays()
	done := finished(implementerReport, sess1, 3, 1)
	done.res.StopHook = &agent.HookOutcome{Unread: errors.New("parse the hook state")}
	report := e.run(t, done)
	if len(*ran) != 1 || len(e.mem.Pulls) != 1 {
		t.Errorf("%d runs of the check, %d pull requests; want the engine's pass and the delivery:\n%s", len(*ran), len(e.mem.Pulls), report)
	}
	mustContain(t, "log", e.logs.String(), `level=WARN msg="stop hook state not read: its blocks and its unstable checks are unknown" issue=4 agent=implementer error="parse the hook state"`)
	lacks(t, "log", e.logs.String(), `msg="stop hook" `)
	lacks(t, "report", report, "Unstable checks")
}
