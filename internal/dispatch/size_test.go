package dispatch

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const sizeTestDesign = "\n\n<!-- ai-harness:design -->\n## Technical design\n\nThe design.\n<!-- /ai-harness:design -->\n"

// sizedBody is a ticket body whose verdict block holds the size line, and a design block when designed.
func sizedBody(sizeLine string, designed bool) string {
	body := "## Summary\nx\n\n" + verdictBegin + "\n**Design:** not needed. one flag\n" + sizeLine + "\n" + verdictEnd + "\n"
	if designed {
		body += sizeTestDesign
	}
	return body
}

func TestParseSizeLine(t *testing.T) {
	tests := []struct {
		rest, value, reason, problem string
	}{
		{"small — one flag in one package", "small", "one flag in one package", ""},
		{"**Medium**: two packages", "medium", "two packages", ""},
		{"LARGE - a new port", "large", "a new port", ""},
		{"tiny — a typo", "", "", "must give the size `small`, `medium` or `large`"},
		{"small", "small", "", "has no reason"},
	}
	for _, tc := range tests {
		t.Run(tc.rest, func(t *testing.T) {
			v, problem := parseSizeLine(tc.rest)
			if v.Value != tc.value || v.Reason != tc.reason || !strings.Contains(problem, tc.problem) || (tc.problem == "") != (problem == "") {
				t.Fatalf("parseSizeLine = %+v, %q", v, problem)
			}
			if problem != "" && !strings.Contains(problem, "`SIZE: small — <reason>`") {
				t.Errorf("the problem does not give the form of the line: %q", problem)
			}
		})
	}
}

// AC-4, EC-12, FR-3: a report without a usable SIZE: line before TICKET: is asked again.
func TestRefinementSizeProblems(t *testing.T) {
	const ticket = "TICKET:\n## Summary\nx\n"
	tests := []struct {
		name, report, want string
	}{
		{"missing", "SUMMARY: s\nDESIGN: not needed — a flag\n" + ticket, "The report has no size"},
		{"after TICKET:", "SUMMARY: s\nDESIGN: not needed — a flag\n" + ticket + "SIZE: small — a flag\n", "The report has no size"},
		{"tiny", "SUMMARY: s\nDESIGN: not needed — a flag\nSIZE: tiny — a flag\n" + ticket, "must give the size"},
		{"no reason", "SUMMARY: s\nDESIGN: not needed — a flag\nSIZE: small\n" + ticket, "`SIZE:` line has no reason"},
		{"valid", "SUMMARY: s\nDESIGN: not needed — a flag\nSIZE: small — a flag\n" + ticket, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rf, ok := parseRefinement(tc.report)
			if !ok {
				t.Fatal("not a report")
			}
			got := strings.Join(rf.problems(true), "\n")
			if tc.want == "" && strings.Contains(got, "SIZE") || tc.want != "" && !strings.Contains(got, tc.want) {
				t.Fatalf("problems = %q, want %q", got, tc.want)
			}
			if strings.Contains(strings.Join(rf.problems(false), "\n"), "size") {
				t.Error("a task that asks no verdict asks no size")
			}
		})
	}
}

// AC-1, AC-2: the size goes into the verdict block after the design line, and into the report.
func TestSizeInTheBlockAndTheReport(t *testing.T) {
	rf, _ := parseRefinement("SUMMARY: s\nDESIGN: not needed — a flag\nSIZE: small — one flag in one package\nTICKET:\n## Summary\nx\n")
	body := refinedBody(rf, "the request")
	if !strings.Contains(body, "**Design:** not needed. a flag\n**Size:** small. one flag in one package\n"+verdictEnd) {
		t.Errorf("block:\n%s", body)
	}
	if size, ok := currentSize(body); !ok || size != "small" {
		t.Errorf("currentSize = %q, %v", size, ok)
	}
	if v, _ := currentVerdict(body); v.normalised() != verdictNotNeeded {
		t.Errorf("verdict = %+v", v)
	}
	var b strings.Builder
	writeVerdictReport(&b, *rf.Verdict, rf.Size, nil)
	if !strings.Contains(b.String(), "**Size:** small. one flag in one package") {
		t.Errorf("report:\n%s", b.String())
	}
}

// AC-3, EC-13: the task asks for the size and shows the block as it stands.
func TestVerdictSectionAsksForTheSize(t *testing.T) {
	current := "**Design:** required. a port\n**Size:** large. a port"
	text := verdictSection(verdictTask{Ask: true, Current: current}).String()
	for _, want := range []string{"`SIZE:` line between `SUMMARY:` and `TICKET:`", "`SIZE: large — <reason>`", current, "your size replace"} {
		if !strings.Contains(text, want) {
			t.Errorf("section misses %q:\n%s", want, text)
		}
	}
}

// FR-6, FR-7, AC-5, AC-6, EC-1, EC-3: the size read leniently from the block, and never as the verdict.
func TestCurrentSize(t *testing.T) {
	tests := []struct {
		name, body string
		size       string
		verdict    bool
	}{
		{"no block", "## Summary\nx\n", "", false},
		{"no size line", verdictBegin + "\n**Design:** required. x\n" + verdictEnd, "", true},
		{"engine's line", sizedBody("**Size:** large. a port", false), "large", true},
		{"edited by hand", sizedBody("- **size**: Medium — edited by hand", false), "medium", true},
		{"unknown value", sizedBody("**Size:** huge. everything", false), "", true},
		{"only the size line", verdictBegin + "\n**Size:** small. one flag\n" + verdictEnd, "small", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			size, ok := currentSize(tc.body)
			if size != tc.size || ok != (tc.size != "") {
				t.Errorf("currentSize = %q, %v; want %q", size, ok, tc.size)
			}
			if v, ok := currentVerdict(tc.body); ok != tc.verdict {
				t.Errorf("currentVerdict = %+v, %v; want found %v", v, ok, tc.verdict)
			}
		})
	}
}

// sizeService is a service on the in-memory forge with the agents of fsys, and a log written to buf.
func sizeService(t *testing.T, cfg agent.Config, buf *bytes.Buffer) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := setup(t, &fakeRunner{})
	svc.Agents = cfg
	svc.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	if buf != nil {
		svc.Log = slog.New(slog.NewTextHandler(buf, nil))
	}
	return mem, svc
}

// override is a level that comes after the definition: the repository's agents.<name>, the state's
// model, or a command's flags.
type sizeOverride struct {
	name  string
	repo  *agent.Settings
	state string
	cmd   Override
}

var sizeOverrides = []sizeOverride{
	{name: "none"},
	{name: "agents.<name>.model", repo: &agent.Settings{Model: "claude-repo-1"}},
	{name: "state model", state: "claude-state-1"},
	{name: "--model", cmd: Override{Model: "claude-cmd-1"}},
	{name: "--effort", cmd: Override{Effort: "max"}},
}

// resolveSized resolves a state run's agent as RunState does, up to a command's override.
func resolveSized(t *testing.T, cfg agent.Config, name, body string, ov sizeOverride) (agent.Agent, sizing) {
	t.Helper()
	if ov.repo != nil {
		var err error
		if cfg, err = cfg.ForRepo(agent.RepoSettings{Agents: map[string]agent.RepoAgent{name: {Settings: *ov.repo}}}); err != nil {
			t.Fatal(err)
		}
	}
	mem, svc := sizeService(t, cfg, nil)
	mem.AddIssue(9, true)
	is, _ := mem.GetIssue(context.Background(), 9)
	is.Body = body
	a, z, err := svc.stateAgent(context.Background(), is, &workflow.Hook{Agent: name, Model: ov.state}, svc.repoPolicy())
	if err != nil {
		t.Fatal(err)
	}
	return ov.cmd.apply(a), z.after(ov.cmd)
}

var sizeBodies = []struct {
	name string
	line string // the size line; "" for a body without a verdict block
}{
	{"none", ""}, {"invalid", "**Size:** huge. x"}, {"small", "**Size:** small. x"}, {"medium", "**Size:** medium. x"}, {"large", "**Size:** large. x"},
}

func bodyOf(line string, designed bool) string {
	if line == "" {
		body := "## Summary\nx\n"
		if designed {
			body += sizeTestDesign
		}
		return body
	}
	return sizedBody(line, designed)
}

// shippedCells are the cells the shipped definitions turn on, by agent (#601): only the implementer's
// small cell.
var shippedCells = map[string]map[string]struct{ model, effort string }{
	"implementer": {"small": {"claude-sonnet-5-5", "high"}},
}

// AC-22, NFR-1, #601 FR-13, AC-8 to AC-10, AC-16: with the shipped definitions, only an undesigned
// small ticket of the implementer takes a cell; every other size, design and agent keeps the agent's
// model and effort, with no note, and so does a repository's agents.<name>.model.
func TestShippedDefinitionsUseOnlyTheirCells(t *testing.T) {
	cfg, err := agent.Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"implementer", "reviewer"} {
		for _, ov := range sizeOverrides {
			base, _ := resolveSized(t, cfg, name, "## Summary\nx\n", ov)
			for _, sz := range sizeBodies {
				for _, designed := range []bool{false, true} {
					w := struct{ model, effort, note string }{base.Model, base.Effort, ""}
					if c, ok := shippedCells[name][agent.CellName(sz.name, designed)]; ok {
						switch {
						case ov.repo != nil: // the repository's agents.<name> turns the map off
						case ov.state != "", ov.cmd.Model != "": // a later model keeps the cell's effort only
							w.effort = c.effort
						case ov.cmd.Effort != "":
							w.model, w.note = c.model, "(size "+sz.name+")"
						default:
							w.model, w.effort, w.note = c.model, c.effort, "(size "+sz.name+")"
						}
					}
					a, z := resolveSized(t, cfg, name, bodyOf(sz.line, designed), ov)
					if a.Model != w.model || a.Effort != w.effort || z.note() != w.note {
						t.Errorf("%s, %s, size %s, designed %v: %s at %q, note %q; want %s at %q, note %q",
							name, ov.name, sz.name, designed, a.Model, a.Effort, z.note(), w.model, w.effort, w.note)
					}
				}
			}
		}
	}
}

// #601 AC-8, AC-10, NFR-2: the shipped implementer's small cell, in the footer, and off under a
// repository's agents.implementer.model: strong.
func TestShippedImplementerSmallCell(t *testing.T) {
	cfg, err := agent.Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	small := sizedBody("**Size:** small. one flag", false)
	a, z := resolveSized(t, cfg, "implementer", small, sizeOverride{name: "none"})
	_, svc := sizeService(t, cfg, nil)
	out := svc.closing(runUsage{id: "1-c1", ticket: 9, sizing: z}, a, agent.Result{CostUSD: 0.5, Turns: 3}, usage.OK)
	if !strings.Contains(out, "claude-sonnet-5-5 · effort high (size small)") || !strings.Contains(out, `"size_cell":true`) {
		t.Errorf("closing of an undesigned small ticket:\n%s", out)
	}
	a, z = resolveSized(t, cfg, "implementer", small, sizeOverride{name: "agents.implementer.model: strong", repo: &agent.Settings{Model: "strong"}})
	if a.Model != "claude-opus-5-5" || z.note() != "" || z.Chose {
		t.Errorf("with agents.implementer.model: strong: %s, %+v", a.Model, z)
	}
}

const cellsImplementer = "name: implementer\nprompt: p.md\nmodel: claude-agent-1\neffort: medium\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n" +
	"model_by_size:\n  small: {model: default, effort: high}\n  medium_designed: {model: default}\n"

func cellsConfig(t *testing.T) agent.Config {
	t.Helper()
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/implementer.yaml": cellsImplementer,
		"agents/reviewer.yaml":    strings.NewReplacer("name: implementer", "name: reviewer", "open_pr", "review").Replace(cellsImplementer),
	}))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// NFR-5, AC-8 to AC-14, AC-18: size × design × cell × override, with definitions that list cells.
func TestCellsChooseTheModel(t *testing.T) {
	const agentModel, cellModel = "claude-agent-1", "claude-sonnet-5-5"
	cfg := cellsConfig(t)
	type want struct{ model, effort, note string }
	byCell := map[string]want{ // with no override
		"small":           {cellModel, "high", "(size small)"},
		"medium_designed": {cellModel, "medium", "(size medium, designed)"},
	}
	for _, name := range []string{"implementer", "reviewer"} {
		for _, sz := range sizeBodies {
			for _, designed := range []bool{false, true} {
				for _, ov := range sizeOverrides {
					w := want{agentModel, "medium", ""}
					if c, ok := byCell[agent.CellName(sz.name, designed)]; ok {
						w = c
					}
					switch {
					case ov.repo != nil:
						w = want{"claude-repo-1", "medium", ""}
					case ov.state != "":
						w.model, w.note = "claude-state-1", ""
					case ov.cmd.Model != "":
						w.model, w.note = "claude-cmd-1", ""
					case ov.cmd.Effort != "":
						w.effort = "max"
					}
					a, z := resolveSized(t, cfg, name, bodyOf(sz.line, designed), ov)
					if a.Model != w.model || a.Effort != w.effort || z.note() != w.note {
						t.Errorf("%s, size %s, designed %v, %s: %s at %q, note %q; want %s at %q, note %q",
							name, sz.name, designed, ov.name, a.Model, a.Effort, z.note(), w.model, w.effort, w.note)
					}
					// FR-16: the record keeps the size of every ticket that has one.
					known := sz.name == "small" || sz.name == "medium" || sz.name == "large"
					if (z.Size != "") != known || known && z.Designed != designed {
						t.Errorf("%s, size %s, designed %v: sizing = %+v", name, sz.name, designed, z)
					}
				}
			}
		}
	}
}

// FR-14, AC-16, AC-17, EC-11: a fix part takes its parent's size; a parent that cannot be read gives
// none, with a warning.
func TestFixPartTakesItsParentsSize(t *testing.T) {
	var logs bytes.Buffer
	mem, svc := sizeService(t, cellsConfig(t), &logs)
	ctx := context.Background()
	mem.AddIssue(20, true)
	if err := mem.EditIssueBody(ctx, 20, sizedBody("**Size:** small. x", false)); err != nil {
		t.Fatal(err)
	}
	hook := &workflow.Hook{Agent: "implementer"}
	part := forge.Issue{Number: 21, Body: "<!-- ai-harness:fix-part #20 entry=3 -->\nFix it."}
	a, z, err := svc.stateAgent(ctx, part, hook, svc.repoPolicy())
	if err != nil || !z.Chose || a.Model != "claude-sonnet-5-5" || z.note() != "(size small)" {
		t.Fatalf("fix part: %s, %+v, %v", a.Model, z, err)
	}
	orphan := forge.Issue{Number: 22, Body: "<!-- ai-harness:fix-part #404 entry=3 -->\nFix it."}
	a, z, err = svc.stateAgent(ctx, orphan, hook, svc.repoPolicy())
	if err != nil || z.Size != "" || a.Model != "claude-agent-1" {
		t.Fatalf("orphan fix part: %s, %+v, %v", a.Model, z, err)
	}
	if out := logs.String(); !strings.Contains(out, "level=WARN") || !strings.Contains(out, "issue=22") || !strings.Contains(out, "error=") {
		t.Errorf("no warning with the issue and the error:\n%s", out)
	}
	// AC-19, EC-8, EC-9: a split part or a bug ticket has no verdict block, so the agent keeps its model.
	for _, body := range []string{"A part of a split.\n" + sizeTestDesign, "## Steps to reproduce\nx\n"} {
		if a, z, _ := svc.stateAgent(ctx, forge.Issue{Number: 23, Body: body}, hook, svc.repoPolicy()); a.Model != "claude-agent-1" || z.Size != "" {
			t.Errorf("body %q: %s, %+v", body, a.Model, z)
		}
	}
}

// FR-15, FR-16, NFR-2: the footer's note and the record's fields, which usage.Read still reads.
func TestSizeInTheFooterAndTheRecord(t *testing.T) {
	_, svc := sizeService(t, cellsConfig(t), nil)
	a := agent.Agent{Name: "implementer", Model: "claude-sonnet-5-5", Effort: "high"}
	res := agent.Result{CostUSD: 1.25, Turns: 3}
	record := regexp.MustCompile(`ai-harness:usage (\{.*\}) -->`)
	tests := []struct {
		name   string
		z      sizing
		note   string
		fields string
	}{
		{"no size", sizing{}, "", ""},
		{"cell chose", sizing{Size: "small", Chose: true}, "claude-sonnet-5-5 · effort high (size small) · ", `"size":"small","designed":false,"size_cell":true`},
		{"designed cell chose", sizing{Size: "medium", Designed: true, Chose: true}, "(size medium, designed) · ", `"size":"medium","designed":true,"size_cell":true`},
		{"size without a cell", sizing{Size: "large", Designed: true}, "", `"size":"large","designed":true,"size_cell":false`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out := svc.closing(runUsage{id: "1-c1", ticket: 5, sizing: tc.z}, a, res, usage.OK)
			footerText, rec, _ := strings.Cut(out, "\n")
			if tc.note != "" && !strings.Contains(footerText, tc.note) || tc.note == "" && strings.Contains(footerText, "(size") {
				t.Errorf("footer %q, want %q", footerText, tc.note)
			}
			m := record.FindStringSubmatch(rec)
			if m == nil {
				t.Fatalf("no record in %q", rec)
			}
			if tc.fields == "" && strings.Contains(m[1], `"size`) || tc.fields != "" && !strings.Contains(m[1], tc.fields) {
				t.Errorf("record %s, want %s", m[1], tc.fields)
			}
			var parsed map[string]any
			if err := json.Unmarshal([]byte(m[1]), &parsed); err != nil {
				t.Fatal(err)
			}
			run, ok, err := usage.Read(footerText)
			if err != nil || !ok || run.Agent != "implementer" || run.CostUSD != 1.25 {
				t.Errorf("usage.Read(footer) = %+v, %v, %v", run, ok, err)
			}
		})
	}
}

// A-4, A-16: eval's replay and `/ai resolve-conflicts` never apply a cell, on a ticket whose state run
// would.
func TestReplayAndResolveConflictsIgnoreTheCell(t *testing.T) {
	ctx := context.Background()
	const agentModel = "claude-agent-1"
	small := sizedBody("**Size:** small. one flag", false)

	t.Run("replay", func(t *testing.T) {
		mem, svc, _ := reviewSetup(t, &scriptRunner{})
		svc.Agents = cellsConfig(t)
		if err := mem.EditIssueBody(ctx, 4, small); err != nil {
			t.Fatal(err)
		}
		is, _ := mem.GetIssue(ctx, 4)
		if _, z, err := svc.stateAgent(ctx, is, &workflow.Hook{Agent: "implementer"}, svc.repoPolicy()); err != nil || !z.Chose {
			t.Fatalf("a state run must use the cell here: %+v, %v", z, err)
		}
		got, err := svc.ReplayRequest(ctx, ReplaySpec{Ticket: 4, Agent: "implementer", Round: 1})
		if err != nil {
			t.Fatal(err)
		}
		if a := got.Request.Agent; a.Model != agentModel || a.Effort != "medium" {
			t.Errorf("replay runs on %s at %q, want %s at medium", a.Model, a.Effort, agentModel)
		}
	})

	t.Run("resolve-conflicts", func(t *testing.T) {
		e := newResolveEnv(t, "status/in-review", &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}}, agent.Result{Text: resolution})
		e.svc.Agents = cellsConfig(t)
		if err := e.mem.EditIssueBody(ctx, 5, small); err != nil {
			t.Fatal(err)
		}
		id := e.command(t, 5, "")
		if len(e.runner.agents) != 1 || e.runner.agents[0].Model != agentModel || e.runner.agents[0].Effort != "medium" {
			t.Fatalf("resolve-conflicts ran %+v, want the implementer on %s at medium", e.runner.agents, agentModel)
		}
		if r := e.report(t, id); strings.Contains(r, "(size") || strings.Contains(r, `"size"`) {
			t.Errorf("the report notes a size:\n%s", r)
		}
	})
}

// AC-9, AC-13, AC-24: a state run on a ticket sized small runs on the cell, says so and logs it; a
// command's `--model` takes the note away, its `--effort` keeps it.
func TestStateRunUsesTheCell(t *testing.T) {
	tests := []struct {
		name, command, model, effort string
		chose                        bool
	}{
		{"cell", "/ai start", "claude-sonnet-5-5", "high", true},
		{"--effort keeps the cell", "/ai start --effort max", "claude-sonnet-5-5", "max", true},
		{"--model takes it, even the cell's", "/ai start --model default", "claude-sonnet-5-5", "high", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mem, svc, runner := moveSetup(t, "feature@6", "todo")
			var logs bytes.Buffer
			svc.Agents, svc.Log = cellsConfig(t), slog.New(slog.NewTextHandler(&logs, nil))
			runner.replies = []agent.Result{{Text: "COMMIT: feat: do it (#5)\n\nDone."}}
			if err := mem.EditIssueBody(context.Background(), 5, sizedBody("**Size:** small. one flag", false)); err != nil {
				t.Fatal(err)
			}
			command(t, mem, svc, tc.command)
			if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
				t.Fatalf("RunState = %v, %v", ran, err)
			}
			if a := runner.agents[0]; a.Model != tc.model || a.Effort != tc.effort {
				t.Errorf("ran on %s at %q, want %s at %q", a.Model, a.Effort, tc.model, tc.effort)
			}
			report := lastComment(mem, 5)
			if got := strings.Contains(report, "(size small) · "); got != tc.chose {
				t.Errorf("footer note %v, want %v:\n%s", got, tc.chose, report)
			}
			if want := `"size":"small","designed":false,"size_cell":` + map[bool]string{true: "true", false: "false"}[tc.chose]; !strings.Contains(report, want) {
				t.Errorf("record misses %s:\n%s", want, report)
			}
			logged := strings.Contains(logs.String(), `msg="model chosen by the ticket's size" issue=5 agent=implementer model=claude-sonnet-5-5`)
			if logged != tc.chose || tc.chose && !strings.Contains(logs.String(), "size=small designed=false") {
				t.Errorf("log of the cell %v, want %v:\n%s", logged, tc.chose, logs.String())
			}
		})
	}
}
