package agent

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// wantEngineDenied fails the test unless every tool of engineDenied is its own argument of rules.
func wantEngineDenied(t *testing.T, what string, rules []string) {
	t.Helper()
	for _, tool := range []string{"ScheduleWakeup", "CronCreate"} {
		if !slices.Contains(rules, tool) {
			t.Errorf("%s: %q is not denied: %v", what, tool, rules)
		}
	}
}

// AC-1, AC-4, AC-5, FR-1 to FR-3, EC-2 to EC-4: every agent of the catalog, with its own deny rules
// and without, with delegation on and off, on a first call and on a resume, denies the scheduling
// tools to the main agent and to the scout.
func TestEveryRunDeniesTheSchedulingTools(t *testing.T) {
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	names := cfg.Names()
	if len(names) == 0 {
		t.Fatal("the catalog has no agent")
	}
	delegations := map[string]Delegation{
		"delegation off": {Off: ReasonCatalog},
		"delegation on":  {On: true, M2: "claude-haiku-5-5", MaxTurns: 5},
	}
	for _, name := range names {
		catalog, err := cfg.Agent(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, ownDeny := range []bool{true, false} {
			for dname, d := range delegations {
				for _, resume := range []string{"", "00000000-0000-4000-8000-000000000000"} {
					a := catalog
					if !ownDeny {
						a.Deny = nil
					}
					req := Request{Agent: a, Task: "t", Delegation: d, Resume: resume}
					what := name + ", " + dname
					if !ownDeny {
						what += ", no deny rules"
					}
					if resume != "" {
						what += ", resumed"
					}
					args := Args(req, InputFiles{Prompt: "prompt-file", Agents: "agents-file"})
					session := flagValues(args, "--disallowedTools")
					wantEngineDenied(t, what+": --disallowedTools", session)
					// Every rule of engineDenied is on the session's command line, which holds it for the
					// scout too; the scout's definition holds its bare names only (#468).
					for _, rule := range engineDenied {
						if !slices.Contains(session, rule) {
							t.Errorf("%s: --disallowedTools lack %q", what, rule)
						}
					}
					if d.On {
						wantEngineDenied(t, what+": scout's disallowedTools", subagents(t, req)[SubagentScout].DisallowedTools)
					}
				}
			}
		}
	}
}

// AC-2, AC-3, AC-6, NFR-1, NFR-2, EC-1, EC-6: a repository's tool rules neither lift the denial nor
// make the configuration invalid, whether they allow the tools or deny them already.
func TestRepositoryToolRulesKeepTheSchedulingToolsDenied(t *testing.T) {
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]RepoAgent{
		"allowed": {Allow: []string{"ScheduleWakeup", "CronCreate"}},
		"denied":  {Deny: []string{"ScheduleWakeup"}},
	}
	for name, ra := range tests {
		t.Run(name, func(t *testing.T) {
			merged, err := cfg.ForRepo(RepoSettings{Agents: map[string]RepoAgent{"implementer": ra}})
			if err != nil {
				t.Fatalf("ForRepo: %v, want the configuration accepted", err)
			}
			a, err := merged.Agent("implementer")
			if err != nil {
				t.Fatal(err)
			}
			for dname, d := range map[string]Delegation{"off": {Off: ReasonCatalog}, "on": merged.Plan(a, false)} {
				req := Request{Agent: a, Task: "t", Delegation: d}
				wantEngineDenied(t, "delegation "+dname, flagValues(Args(req, InputFiles{}), "--disallowedTools"))
				if d.On {
					wantEngineDenied(t, "delegation "+dname+": scout", subagents(t, req)[SubagentScout].DisallowedTools)
				}
			}
		})
	}
}

// TestSchedulingToolsDeniedIntegration checks with the pinned CLI that the deny rule wins over an
// allow rule for the same tool, and that a refused wakeup does not keep the CLI alive or fail the
// run (AC-7, AC-8, A-3, EC-5). Opt in with HARNESS_CLAUDE_IT=1.
func TestSchedulingToolsDeniedIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	// The wakeup is 20 minutes ahead: the timeout stops a CLI that waits for it long before then.
	a := Agent{Name: "assistant", Model: "claude-haiku-5-5", MaxTurns: 4, Timeout: 5 * time.Minute,
		Prompt: "Follow the task exactly.", Allow: []string{"Read", "ScheduleWakeup", "CronCreate"}}
	dir := t.TempDir()
	cli := newITRunner(t, a, dir, itOptions{}).cli
	start := time.Now()
	res, err := cli.Run(context.Background(), Request{Agent: a, Dir: dir,
		Task: "This is a tool test. Call the ScheduleWakeup tool once, with delaySeconds 1200 and the prompt `continue`. Whether it works or is refused, then reply with the single word done."})
	if err != nil {
		t.Fatalf("Run after %s: %v (%+v)", time.Since(start), err, res)
	}
	if elapsed := time.Since(start); elapsed >= 20*time.Minute {
		t.Errorf("Run returned after %s, not before the wakeup's delay", elapsed)
	}
	if res.IsError || !strings.Contains(strings.ToLower(res.Text), "done") {
		t.Errorf("result = %+v, want a success that says done", res)
	}
}
