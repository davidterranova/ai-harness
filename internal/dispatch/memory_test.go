package dispatch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/memwatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

const mebi = 1 << 20

// memSource gives the samples the current call or check plays, and fails every other one.
type memSource struct {
	on    atomic.Bool
	asked chan struct{}
	next  chan memwatch.Sample
}

func newMemSource() *memSource {
	return &memSource{asked: make(chan struct{}), next: make(chan memwatch.Sample)}
}

func (m *memSource) Sample(memwatch.Place) (memwatch.Sample, error) {
	if !m.on.Load() {
		return memwatch.Sample{}, errors.New("no memory to read")
	}
	m.asked <- struct{}{}
	s := <-m.next
	if s.Limit == 0 {
		return memwatch.Sample{}, errors.New("the sample fails")
	}
	return s, nil
}

// memPlay is the memory while a call or a check runs: the samples while its processes run, then those
// taken after they have ended. A zero sample is one that fails.
type memPlay struct{ running, late []memwatch.Sample }

// play gives the window of ctx the samples of p, each once the one before is counted.
func (m *memSource) play(ctx context.Context, p memPlay) {
	if len(p.running) == 0 {
		return
	}
	m.on.Store(true)
	for _, s := range p.running {
		<-m.asked
		m.next <- s
	}
	<-m.asked // the last running sample is counted
	memwatch.ProcessesEnded(ctx)
	late := p.late
	if len(late) == 0 {
		late = []memwatch.Sample{{}}
	}
	for i, s := range late {
		if i > 0 {
			<-m.asked
		}
		if i == len(late)-1 {
			m.on.Store(false)
		}
		m.next <- s
	}
}

// memRunner plays the memory of each call before runner answers it.
type memRunner struct {
	agent.Runner
	src   *memSource
	plays []memPlay
	n     int
}

func (r *memRunner) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	if r.n < len(r.plays) {
		r.src.play(ctx, r.plays[r.n])
	}
	r.n++
	return r.Runner.Run(ctx, req)
}

// withMemory gives svc a scripted memory: calls and checks are played in their order, and every later
// one reads none.
func withMemory(svc *Service, calls, checks []memPlay) {
	src := newMemSource()
	svc.Memory, svc.memoryEvery = src, time.Millisecond
	svc.Runner = &memRunner{Runner: svc.Runner, src: src, plays: calls}
	if svc.States == nil {
		return
	}
	run, n := svc.States.Checks, 0
	svc.States.Checks = func(ctx context.Context, dir, command string) (string, error) {
		if n < len(checks) {
			src.play(ctx, checks[n])
		}
		n++
		return run(ctx, dir, command)
	}
}

// memAt is a sample sec seconds after the job's start, with used MiB of 1,850 in use.
func memAt(sec, used int, pages uint64) memwatch.Sample {
	return memwatch.Sample{At: jobStart.Add(time.Duration(sec) * time.Second), Place: "/", Scope: memwatch.ScopeJob, Used: int64(used) * mebi, Limit: 1850 * mebi, Refaults: &pages}
}

// memFor is a play of seconds, with used MiB in use and rate pages re-read per second.
func memFor(seconds, used int, rate uint64) memPlay {
	var p memPlay
	for sec := 0; sec <= seconds; sec += 10 {
		p.running = append(p.running, memAt(sec, used, uint64(sec)*rate))
	}
	return p
}

// The two measured runs of #816, with the use A-7 estimates.
func stalledFor(seconds int) memPlay { return memFor(seconds, 1690, 533_000) }
func healthyFor(seconds int) memPlay { return memFor(seconds, 900, 19) }

const (
	jobShort     = "⚠️ The job ran short of memory while the `implementer` agent's run was under way: its use peaked at 1690 MiB of a limit of 1850 MiB, without the file cache that can be reclaimed."
	machineShort = "⚠️ The machine ran short of memory while the `implementer` agent's run was under way: its use peaked at 1690 MiB of 1850 MiB. These figures include whatever else ran on it."
)

// The cause, the figures and the report of an implementer's run, by the memory of its calls and checks
// (#816 AC-2, AC-3, AC-5 to AC-8, AC-10, AC-13, AC-14, AC-22, AC-23).
func TestTheMemoryOfAFailedRun(t *testing.T) {
	then := func(p memPlay, late ...memwatch.Sample) memPlay { p.late = late; return p }
	plus := func(p memPlay, more ...memwatch.Sample) memPlay { p.running = append(p.running, more...); return p }
	each := func(p memPlay, change func(*memwatch.Sample)) memPlay {
		for i := range p.running {
			change(&p.running[i])
		}
		return p
	}
	timeout := func(e *reserveEnv) []runStep { return []runStep{timedOut(e.left(20 * time.Minute))} }
	failing := append(twice(time.Minute, errCheck), twice(time.Minute, errCheck)...)
	done := finished(implementerReport, sess1, 3, 1)
	gap := stalledFor(20)
	gap.running = append(gap.running, memwatch.Sample{}, memAt(75, 1690, 75*533_000))
	tests := []struct {
		name          string
		runs          []checkRun
		steps         func(*reserveEnv) []runStep
		calls, checks []memPlay
		cause         usage.Cause
		pressure      float64 // -1 for none recorded
		peak          int64
		sentence      string
	}{
		{"the stalled run (AC-2, AC-3)", nil, timeout, []memPlay{stalledFor(120)}, nil, usage.CauseMemory, 120, 1690, jobShort},
		{"the healthy run (AC-6)", nil, timeout, []memPlay{healthyFor(120)}, nil, usage.CauseTimeout, 0, 900, ""},
		{"many pages far from the limit (AC-7)", nil, timeout, []memPlay{memFor(120, 900, 533_000)}, nil, usage.CauseTimeout, 0, 900, ""},
		{"pressure that ended (AC-8)", nil, timeout, []memPlay{plus(stalledFor(90), memAt(100, 900, 90*533_000+1))}, nil, usage.CauseTimeout, 90, 1690, ""},
		{"short pressure (AC-8)", nil, timeout, []memPlay{stalledFor(50)}, nil, usage.CauseTimeout, 50, 1690, ""},
		{"no source (AC-10)", nil, timeout, nil, nil, usage.CauseTimeout, -1, 0, ""},
		{"no count of re-read pages (AC-13)", nil, timeout, []memPlay{each(stalledFor(120), func(s *memwatch.Sample) { s.Refaults = nil })}, nil, usage.CauseTimeout, -1, 1690, ""},
		{"a failed and a late sample (AC-14)", nil, timeout, []memPlay{gap}, nil, usage.CauseMemory, 75, 1690, jobShort},
		{"a low sample after the kill (AC-22)", nil, timeout, []memPlay{then(stalledFor(120), memAt(130, 100, 120*533_000+1))}, nil, usage.CauseMemory, 120, 1690, jobShort},
		{"the machine's memory (AC-23)", nil, timeout, []memPlay{each(stalledFor(120), func(s *memwatch.Sample) { s.Scope = memwatch.ScopeMachine })}, nil, usage.CauseMemory, 120, 1690, machineShort},
		{"a stall keeps its cause (TD-5 of #808)", nil, func(*reserveEnv) []runStep {
			return []runStep{{err: &agent.StalledError{Agent: "implementer", Silence: 12 * time.Minute}}}
		}, []memPlay{stalledFor(120)}, nil, usage.CauseStalled, 120, 1690, ""},
		{"the job deadline (AC-5)", nil, func(e *reserveEnv) []runStep {
			e.left(30 * time.Minute)()
			return []runStep{timedOut(e.left(5 * time.Minute))}
		}, []memPlay{stalledFor(60)}, nil, usage.CauseMemory, 60, 1690, jobShort},
		{"a failing check (AC-5)", failing, func(*reserveEnv) []runStep { return []runStep{done, done} },
			nil, []memPlay{{}, {}, {}, stalledFor(60)}, usage.CauseMemory, 60, 1690, jobShort},
		{"a healthy failing check after a stalled one", failing, func(*reserveEnv) []runStep { return []runStep{done, done} },
			nil, []memPlay{{}, {}, stalledFor(60), healthyFor(60)}, usage.CauseChecks, 60, 1690, ""},
		{"a refused call (AC-5)", twice(3*time.Minute, errCheck), func(e *reserveEnv) []runStep {
			return []runStep{ending(done, e.left(10*time.Minute))}
		}, nil, []memPlay{{}, stalledFor(60)}, usage.CauseMemory, 60, 1690, jobShort},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newReserveEnv(t, []string{"a"}, tt.runs...)
			withMemory(e.svc, tt.calls, tt.checks)
			report := e.run(t, tt.steps(e)...)
			runs, err := usage.ReadAll(report) // the run's own record first, then those of its resumed calls
			if err != nil || len(runs) == 0 {
				t.Fatalf("no record, %v:\n%s", err, report)
			}
			rec := runs[0].Record
			for _, seg := range runs[1:] {
				if seg.Record.Cause != tt.cause || seg.Record.MemoryPeakBytes != nil {
					t.Errorf("segment %+v, want the run's cause and no memory", seg.Record)
				}
			}
			pressure := -1.0
			if rec.MemoryPressureS != nil {
				pressure = *rec.MemoryPressureS
			}
			if rec.Outcome != usage.Failed || rec.Cause != tt.cause || pressure != tt.pressure {
				t.Errorf("%s %q with %v s of pressure, want failed %q with %v:\n%s", rec.Outcome, rec.Cause, pressure, tt.cause, tt.pressure, report)
			}
			switch {
			case tt.peak == 0:
				if rec.MemoryPeakBytes != nil || rec.MemoryLimitBytes != nil || rec.MemoryScope != "" {
					t.Errorf("record %+v, want no memory", rec)
				}
			case rec.MemoryPeakBytes == nil || *rec.MemoryPeakBytes != tt.peak*mebi || rec.MemoryLimitBytes == nil || *rec.MemoryLimitBytes != 1850*mebi:
				t.Errorf("record %+v, want a peak of %d MiB of 1850", rec, tt.peak)
			}
			if want := map[bool]string{true: "machine", false: "job"}[tt.sentence == machineShort]; tt.peak > 0 && rec.MemoryScope != want {
				t.Errorf("scope %q, want %q", rec.MemoryScope, want)
			}
			if n := strings.Count(report, "short of memory"); tt.sentence == "" && n != 0 || tt.sentence != "" && (n != 1 || !strings.Contains(report, "\n\n"+tt.sentence+"\n\n<sub>implementer")) {
				t.Errorf("%d sentences on the memory, want %q before the footer:\n%s", n, tt.sentence, report)
			}
		})
	}
}

// The work of a run stopped while short of memory is kept as at a timeout, its record has the same cause,
// and the healthy checks that describe the work do not change it (#816 AC-3, AC-4).
func TestTheWorkOfARunShortOfMemoryIsKept(t *testing.T) {
	e := newReserveEnv(t, []string{"a"})
	withMemory(e.svc, []memPlay{stalledFor(120)}, []memPlay{healthyFor(70)})
	report := e.run(t, timedOut(e.left(20*time.Minute)))
	if len(e.work.pushed) != 1 || len(e.mem.Pulls) != 1 {
		t.Fatalf("pushed %v, %d pull requests:\n%s", e.work.pushed, len(e.mem.Pulls), report)
	}
	if got := keptRecord(t, e.svc, e.mem, 4).Cause; got != "memory" {
		t.Errorf("cause of the unfinished work = %q", got)
	}
	if rec := recordOf(t, report); rec.Cause != usage.CauseMemory || *rec.MemoryPressureS != 120 {
		t.Errorf("record %+v", rec)
	}
	mustContain(t, "report", report, "timed out after 40m0s", "in the draft pull request", jobShort)
	mustContain(t, "log", e.logs.String(), `msg="unfinished work kept"`, "cause=memory")
}

// The record adds up every call and check of the run (#816 AC-1), and a run that did its job has no cause
// and no sentence (AC-9). The log has one warning with the figures (AC-19).
func TestTheRecordAddsUpTheMemoryOfTheRun(t *testing.T) {
	e := newReserveEnv(t, []string{"a"}, twice(time.Minute, errCheck)...)
	first := stalledFor(70)
	kills := []uint64{2, 5}
	first.running[0].OOMKills, first.running[7].OOMKills = &kills[0], &kills[1]
	withMemory(e.svc, []memPlay{first, memFor(20, 1750, 50_000)}, []memPlay{memFor(30, 1600, 50_000), healthyFor(20), healthyFor(20)})
	report := e.run(t, finished(implementerReport, sess1, 3, 1), finished("COMMIT: fix: x (#4)\n\nFixed.", sess1, 2, 1))
	runs, err := usage.ReadAll(report)
	if err != nil || len(runs) != 2 {
		t.Fatalf("%d records, %v; want the run's and its segment's:\n%s", len(runs), err, report)
	}
	rec := runs[0].Record
	if rec.Outcome != usage.OK || rec.Cause != "" || *rec.MemoryPeakBytes != 1750*mebi || *rec.MemoryLimitBytes != 1850*mebi || *rec.MemoryPressureS != 120 || rec.MemoryScope != "job" {
		t.Errorf("record %+v, want 1750 MiB of 1850 and 120 s", rec)
	}
	if seg := runs[1].Record; seg.MemoryPeakBytes != nil || seg.MemoryPressureS != nil || seg.MemoryScope != "" {
		t.Errorf("the segment's record has a memory: %+v", seg)
	}
	if strings.Contains(report, "short of memory") {
		t.Errorf("the report of a run that did its job speaks of the memory:\n%s", report)
	}
	if n := strings.Count(e.logs.String(), "the run was short of memory"); n != 1 {
		t.Errorf("%d warnings, want 1:\n%s", n, e.logs)
	}
	mustContain(t, "log", e.logs.String(), fmt.Sprintf(`level=WARN msg="the run was short of memory" issue=4 agent=implementer peak_bytes=%d limit_bytes=%d scope=job pressure_s=120 oom_kills=3`, 1750*mebi, 1850*mebi))
}

// A deferred run has its figures and no cause (#816 AC-9, EC-9).
func TestADeferredRunHasItsMemoryAndNoCause(t *testing.T) {
	e := newReserveEnv(t, nil)
	withMemory(e.svc, []memPlay{stalledFor(60)}, nil)
	report := e.run(t, runStep{res: agent.Result{Turns: 2, CostUSD: 1}, err: &agent.UsageLimitError{Agent: "implementer", ResetAt: jobStart.Add(3 * time.Hour)}})
	rec := recordOf(t, report)
	if rec.DeferredUntil.IsZero() || rec.Cause != "" || rec.MemoryPressureS == nil || *rec.MemoryPressureS != 60 || strings.Contains(report, "short of memory") {
		t.Errorf("record %+v, want a deferred one with 60 s:\n%s", rec, report)
	}
}

// A push that fails after a check short of memory is the engine's failure (#816 TD-4).
func TestAFailedPushAfterPressureKeepsItsCause(t *testing.T) {
	e := newReserveEnv(t, []string{"a"})
	e.work.pushErr = errors.New("connection refused")
	withMemory(e.svc, nil, []memPlay{stalledFor(60)})
	if rec := recordOf(t, e.run(t, finished(implementerReport, sess1, 3, 1))); rec.Cause != usage.CauseOther || *rec.MemoryPressureS != 60 {
		t.Errorf("record %+v, want the cause other and 60 s", rec)
	}
}

// What makes a run fail decides whether its last window counts (#816 TD-4).
func TestTheLastWindowCountsForItsOwnFailure(t *testing.T) {
	boom := errorString("boom")
	for name, tt := range map[string]struct {
		err   error
		check bool
		want  usage.Cause
	}{
		"an error of the call":                       {ofWork(boom), false, usage.CauseMemory},
		"a turn limit":                               {notResumed(ofWork(&agent.TurnLimitError{}), "no session"), false, usage.CauseMemory},
		"a refused turn-limit resume":                {&refusedCallError{call: callTurnLimit, cause: &agent.TurnLimitError{}}, false, usage.CauseMemory},
		"no report":                                  {&reportError{"no COMMIT"}, false, usage.CauseMemory},
		"an unusable report":                         {&unusableError{}, false, usage.CauseMemory},
		"no report, after a check that passed":       {&reportError{"no COMMIT"}, true, usage.CauseReport},
		"a failing check":                            {&checksError{msg: "a fails"}, true, usage.CauseMemory},
		"an engine step":                             {boom, false, usage.CauseOther},
		"a changed git state":                        {&checkoutError{boom}, false, usage.CauseOther},
		"a changed git state and a call that failed": {errors.Join(&checkoutError{boom}, ofWork(&agent.TimeoutError{})), false, usage.CauseMemory},
		"an agent that could not start":              {ofWork(&agent.StartError{Reason: "no CLI"}), false, usage.CauseCannotStart},
	} {
		t.Run(name, func(t *testing.T) {
			src := newMemSource()
			g := &resumeGate{memory: memwatch.New(src, time.Millisecond)}
			ctx, done := g.watch(context.Background(), tt.check)
			src.play(ctx, stalledFor(60))
			done()
			if got := g.causeOf(tt.err); got != tt.want {
				t.Errorf("cause %q, want %q", got, tt.want)
			}
		})
	}
}

// The challenger's figures are its own: the refiner's record has none of them (#816 EC-11).
func TestTheChallengerHasItsOwnMemory(t *testing.T) {
	runner := &roleRunner{replies: map[string][]agent.Result{"refiner": {firstReport}, challengerAgent: {garbage, garbage}}}
	mem, svc := challengeSetup(t, runner, true)
	withMemory(svc, []memPlay{healthyFor(20), {}, stalledFor(70)}, nil)
	if _, err := svc.RunState(context.Background(), 5); err != nil {
		t.Fatal(err)
	}
	report := lastComment(mem, 5)
	runs, err := usage.ReadAll(report)
	if err != nil || len(runs) < 2 {
		t.Fatalf("%d records, %v:\n%s", len(runs), err, report)
	}
	for _, run := range runs {
		rec := run.Record
		if rec.Agent == "refiner" && (*rec.MemoryPeakBytes != 900*mebi || *rec.MemoryPressureS != 0 || rec.Cause != "") {
			t.Errorf("refiner's record %+v", rec)
		}
		if rec.RunID == runs[0].Record.RunID+"-"+challengerAgent && (*rec.MemoryPeakBytes != 1690*mebi || *rec.MemoryPressureS != 70 || rec.Cause != usage.CauseMemory) {
			t.Errorf("challenger's record %+v", rec)
		}
	}
	if strings.Count(report, "short of memory") != 1 {
		t.Errorf("want one sentence:\n%s", report)
	}
	mustContain(t, "report", report, "while the `challenger` agent's run was under way")
}

// An `/ai ask` and the retro measure their own runs (#816 A-9).
func TestACommandAndTheRetroHaveTheirMemory(t *testing.T) {
	t.Run("ask", func(t *testing.T) {
		mem, svc := setup(t, &fakeRunner{err: &agent.TimeoutError{Agent: "assistant", Timeout: time.Minute}})
		withMemory(svc, []memPlay{stalledFor(60)}, nil)
		mem.AddComment(7, "dev", "/ai ask what?")
		if _, err := svc.HandleIssue(context.Background(), 7); err != nil {
			t.Fatal(err)
		}
		if rec := recordOf(t, lastComment(mem, 7)); rec.Cause != usage.CauseMemory || *rec.MemoryPressureS != 60 {
			t.Errorf("record %+v", rec)
		}
	})
	t.Run("retro", func(t *testing.T) {
		_, svc := retroSetup(t, &scriptRunner{replies: []agent.Result{{Text: "nothing"}, {Text: "nothing"}}})
		withMemory(svc, []memPlay{{}, stalledFor(60)}, nil)
		res := svc.Retro(context.Background(), retroDigest, retroInput(), false)
		if rec := recordOf(t, res.Comment); res.Action != RetroFailed || rec.Cause != usage.CauseMemory || *rec.MemoryPressureS != 60 {
			t.Errorf("record %+v of a retro that %s", rec, res.Action)
		}
	})
}
