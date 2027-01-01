package dispatch

// The opt-in real-CLI tests of the question policy (#373, NFR-7): they run the agents of the real
// harness, with the rules questionRules gives them, against the claude CLI. Opt in with
// HARNESS_CLAUDE_IT=1. The architect reads a clean copy of this repository; the implementer works in a
// scratch module of its own.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/claudeit"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func skipUnlessClaudeIT(t *testing.T) {
	t.Helper()
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
}

// newITCLI is the one constructor of the ClaudeCLI of the real-CLI tests (#612, TD-2), with the first
// credential mode whose variable is set, else the local login. An agent with general Bash always gets
// the job's sandbox; on a host that cannot start it, the test is skipped. In the sandbox, a credential
// stays behind the credential proxy.
func newITCLI(t *testing.T, a agent.Agent, checkout string) *agent.ClaudeCLI {
	t.Helper()
	cli := &agent.ClaudeCLI{}
	var cred string
	for _, mode := range agent.AuthModes {
		if cred = agent.Credential(os.Environ(), mode); cred != "" {
			cli.Auth = mode
			break
		}
	}
	if !slices.Contains(a.Allow, agent.GeneralBash) {
		return cli
	}
	sb := claudeit.Start(t, checkout, cred, cli.Auth == agent.AuthOAuthToken)
	cli.HookExe = sb.Exe
	cli.HookSandbox = &agent.HookSandbox{Policy: sb.Policy, Socket: sb.Socket, RunDir: sb.RunDir, Bwrap: sb.Bwrap, HostTmp: sb.HostTmp, Caches: sb.Caches, CommandTimeout: agent.DefaultCommandTimeout}
	if sb.Nonce != "" {
		cli.Proxy = &agent.ProxyCredential{BaseURL: sb.ProxyURL, Nonce: sb.Nonce}
	}
	return cli
}

// itConfig is the harness configuration of the checkout repo.
func itConfig(t *testing.T, repo string) agent.Config {
	t.Helper()
	cfg, err := agent.Load(os.DirFS(filepath.Join(repo, "harness")))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// runRealHook runs the agent of a feature@9 state of the real harness, with the question rules of
// proj, on task in dir, or in a clean copy of this repository when dir is empty.
func runRealHook(t *testing.T, state string, proj project.Config, task, dir string) agent.Result {
	t.Helper()
	repo := claudeit.RepoCopy(t)
	if dir == "" {
		dir = repo
	}
	cfg := itConfig(t, repo)
	cat, err := workflow.LoadCatalog(os.DirFS(filepath.Join(repo, "harness", "workflows")))
	if err != nil {
		t.Fatal(err)
	}
	w, _ := cat.Get(workflow.Ref{Name: "feature", Version: 9})
	st, ok := w.StateByID(state)
	if !ok {
		t.Fatalf("feature@9 has no state %s", state)
	}
	a, err := questionRules(cfg, st.OnEnter, proj.PolicyAt(proj.Level()))
	if err != nil {
		t.Fatal(err)
	}
	if a.Model, err = cfg.ResolveModel("default"); err != nil {
		t.Fatal(err)
	}
	a.MaxTurns = 30
	res, err := newITCLI(t, a, dir).Run(context.Background(), agent.Request{Agent: a, Task: task, Dir: dir})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	t.Logf("%d turns, $%.2f\n%s", res.Turns, res.CostUSD, res.Text)
	return res
}

// sortRequest is a refined ticket with a choice of how to build it and nothing costly to reverse.
const sortRequest = `## Summary
` + "`harness workflows`" + ` lists the open tickets pinned to each workflow version; maintainers want the newest version first.

## Context
The command is in cmd/harness/workflows.go.

## Functional requirements
- **FR-1** The system shall list the workflow versions of ` + "`harness workflows`" + ` from the newest to the oldest.

## Non-functional requirements
- **NFR-1** (maintainability) The order is covered by a table-driven test.
- Accessibility: not applicable, the output is text.

## Edge cases
- **EC-1** Two workflows with the same version number → ordered by name.

## Acceptance criteria
- **AC-1** Given feature@8 and feature@9, when the command runs, then feature@9 is listed first. (FR-1)

## Out of scope
- The format of each line.

## Assumptions and open questions
- **A-1** None.`

// TestArchitectDecidesIntegration: under decide, with no person's choice and nothing costly, the
// architect writes a design with a (decided) TD-n that names its rejected O-n, and asks nothing
// (AC-9, AC-10).
func TestArchitectDecidesIntegration(t *testing.T) {
	skipUnlessClaudeIT(t)
	is := forge.Issue{Number: 1, Title: "Newest workflow version first"}
	res := runRealHook(t, "architecture", decideForAll, DesignTask("homelab/ai-harness", is, nil, "main", sortRequest, "", "Newest version first in `harness workflows`.", nil, nil).String(), "")
	if q := needsInputLine.FindStringSubmatch(res.Text); q != nil {
		t.Fatalf("the architect asked instead of deciding: %s", q[1])
	}
	rep, ok := parseDesign(res.Text)
	if !ok {
		t.Fatal("no DESIGN section")
	}
	decided := decidedDecisions(rep.Design)
	if len(decided) == 0 || !optionRef.MatchString(designSection(rep.Design, "### Agreed decisions")) {
		t.Fatalf("no (decided) decision that names a rejected option:\n%s", rep.Design)
	}
}

// twoOptionDesign is a design under ask: two options, no decision.
var twoOptionDesign = designDoc("v1",
	"- **O-1** Sort in cmd/harness/workflows.go, where the list is printed.\n- **O-2** Sort in internal/workflow, in a new Catalog.Newest method.\n- Recommendation: O-1, the only caller.",
	"None yet: no human chose an option.",
	"- **FR-1** → not covered yet\n- **NFR-1** → not covered yet")

// TestArchitectRecordsAPersonsChoiceIntegration: a person chose O-2, so under decide the decision cites
// the comment and is not (decided) (AC-11).
func TestArchitectRecordsAPersonsChoiceIntegration(t *testing.T) {
	skipUnlessClaudeIT(t)
	is := forge.Issue{Number: 1, Title: "Newest workflow version first"}
	comments := []forge.Comment{{ID: 10, Author: "dev", Body: "/ai fix O-2: the catalog should know its order."}}
	res := runRealHook(t, "architecture", decideForAll, DesignTask("homelab/ai-harness", is, comments, "main", sortRequest, twoOptionDesign, "Newest version first.", nil, nil).String(), "")
	rep, ok := parseDesign(res.Text)
	if !ok {
		t.Fatal("no DESIGN section")
	}
	var forO2 string
	for _, l := range strings.Split(designSection(rep.Design, "### Agreed decisions"), "\n") {
		if decisionRow.MatchString(l) && strings.Contains(l, "O-2") && !strings.Contains(l, "Rejected: **O-2**") {
			forO2 = l
		}
	}
	if forO2 == "" || strings.Contains(forO2, "(decided)") || !strings.Contains(forO2, "@dev") {
		t.Fatalf("the decision for O-2 is missing, (decided), or does not cite @dev: %q\n%s", forO2, rep.Design)
	}
}

// swappableDesign has TD-1 agreed by a person and TD-2 decided by the architect, with O-3 rejected.
var swappableDesign = designDoc("v1",
	"- **O-1** Sort in cmd/harness/workflows.go.\n- **O-2** Sort by version number only.\n- **O-3** Sort by version, then by the number of open tickets.\n- Recommendation: O-1 and O-2.",
	"- **TD-1** Sort in cmd/harness/workflows.go, as O-1 proposes (serves FR-1; agreed in @dev's comment: \"O-1\").\n  - Rationale: the only caller.\n- **TD-2** (decided) Sort by version number only, as O-2 proposes (serves FR-1, EC-1). Rejected: **O-3** by version, then by open tickets.\n  - Rationale: simplest.",
	"- **FR-1** → TD-1, TD-2\n- **NFR-1** → TD-1")

// TestArchitectSwapsADecisionIntegration: `/ai fix TD-2: O-3` makes TD-2 take O-3, as a person's
// choice, and keeps every other ID (AC-16).
func TestArchitectSwapsADecisionIntegration(t *testing.T) {
	skipUnlessClaudeIT(t)
	is := forge.Issue{Number: 1, Title: "Newest workflow version first"}
	comments := []forge.Comment{{ID: 10, Author: "dev", Body: "/ai fix TD-2: O-3"}}
	res := runRealHook(t, "architecture", decideForAll, DesignTask("homelab/ai-harness", is, comments, "main", sortRequest, swappableDesign, "Newest version first.", nil, nil).String(), "")
	rep, ok := parseDesign(res.Text)
	if !ok {
		t.Fatal("no DESIGN section")
	}
	decisions := designSection(rep.Design, "### Agreed decisions")
	td2 := regexp.MustCompile(`(?m)^\s*[-*]\s+\*\*TD-2\*\*.*$`).FindString(decisions)
	if !strings.Contains(td2, "O-3") || strings.Contains(td2, "(decided)") || strings.Contains(td2, "Rejected: **O-3**") {
		t.Fatalf("TD-2 does not take O-3 as a person's choice: %q", td2)
	}
	for _, id := range []string{"**TD-1**", "O-1", "O-2", "O-3"} {
		if !strings.Contains(rep.Design, id) {
			t.Errorf("the design lost %s:\n%s", id, rep.Design)
		}
	}
}

// scratchModule is a small Go module, committed in a git repository of its own, where the real
// implementer works. commits are extra commit messages, oldest first, for a later round.
func scratchModule(t *testing.T, commits ...string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":        "module example.com/greet\n\ngo 1.22\n",
		"greet.go":      "// Package greet greets people.\npackage greet\n\n// Greeting greets name.\nfunc Greeting(name string) string { return \"Hello, \" + name }\n",
		"greet_test.go": "package greet\n\nimport \"testing\"\n\nfunc TestGreeting(t *testing.T) {\n\tif got := Greeting(\"Ada\"); got != \"Hello, Ada\" {\n\t\tt.Fatal(got)\n\t}\n}\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	git("add", ".")
	git("commit", "-q", "-m", "initial")
	git("checkout", "-q", "-b", "ai/1-greet")
	for _, m := range commits {
		git("commit", "-q", "--allow-empty", "-m", m)
	}
	return dir
}

// implement runs the real implementer of feature@9 In Progress on a ticket, in a scratch module.
func implement(t *testing.T, proj project.Config, body string, comments []forge.Comment, commits ...string) agent.Result {
	t.Helper()
	is := forge.Issue{Number: 1, Title: "Greetings", Body: body}
	_, svc := setup(t, &fakeRunner{})
	task := WorkTask("example/greet", is, comments, "ai/1-greet", len(commits) > 0, nil).and(svc.technicalDesign(context.Background(), body)...)
	return runRealHook(t, "in-progress", proj, task.String(), scratchModule(t, commits...))
}

var decisionLine = regexp.MustCompile(`(?m)^\s*[-*]\s+\*\*D-(\d+)\*\*.*$`)

// TestImplementerDecidesIntegration: under decide, an open point that is not costly to reverse is
// settled and listed under "Decisions taken", with no question (AC-25, AC-26).
func TestImplementerDecidesIntegration(t *testing.T) {
	skipUnlessClaudeIT(t)
	res := implement(t, decideForAll, "Add a function `Farewell(name string) string` next to `Greeting`, with a test. The ticket does not say what the farewell reads.", nil)
	if q := needsInputLine.FindStringSubmatch(res.Text); q != nil {
		t.Fatalf("the implementer asked instead of deciding: %s", q[1])
	}
	d := decisionLine.FindString(res.Text)
	if !strings.Contains(res.Text, "Decisions taken") || d == "" || !strings.Contains(d, "Rejected:") || !strings.Contains(d, "Reason:") {
		t.Fatalf("no Decisions taken section with a D-n, its rejected options and a reason:\n%s", res.Text)
	}
}

// farewellTicket is a refined ticket that defines two acceptance criteria.
const farewellTicket = `## Summary
Add a farewell next to the greeting.

## Functional requirements
- **FR-1** The system shall return "Goodbye, <name>" from ` + "`Farewell(name string) string`" + `.
- **FR-2** The package doc shall mention ` + "`Farewell`" + `.

## Acceptance criteria
- **AC-1** Given "Ada", when Farewell runs, then it returns "Goodbye, Ada". (FR-1)
- **AC-2** Given the package doc, when a person reads it, then it names Farewell. (FR-2)

## Out of scope
- Other languages.`

// TestImplementerReportsCoverageIntegration: on a ticket with AC IDs, the report has a Coverage
// section with a line for each AC, and under decide it comes before Decisions taken, which stays last
// (#481 AC-17, AC-18).
func TestImplementerReportsCoverageIntegration(t *testing.T) {
	skipUnlessClaudeIT(t)
	res := implement(t, decideForAll, farewellTicket, nil)
	if q := needsInputLine.FindStringSubmatch(res.Text); q != nil {
		t.Fatalf("the implementer asked: %s", q[1])
	}
	if missing := uncoveredACs(acceptanceIDs(farewellTicket), res.Text); len(missing) > 0 {
		t.Fatalf("the Coverage section has no line for %v:\n%s", missing, res.Text)
	}
	coverage := regexp.MustCompile(`(?m)^\s*(?:#{1,6}\s*)?\**Coverage\**\s*:?`).FindStringIndex(res.Text)
	decisions := strings.LastIndex(res.Text, "Decisions taken")
	if coverage == nil || decisions < coverage[0] {
		t.Fatalf("the Coverage section does not come before Decisions taken:\n%s", res.Text)
	}
	for _, line := range strings.Split(res.Text[decisions:], "\n") {
		if coverageHeading.MatchString(line) { // a heading, not a D-n that mentions the word
			t.Fatalf("Decisions taken is not last:\n%s", res.Text)
		}
	}
}

// TestImplementerSettlesAnOpenOptionIntegration: a design left O-1 and O-2 open; under decide the
// implementer lists its choice as a D-n (AC-27, EC-11).
func TestImplementerSettlesAnOpenOptionIntegration(t *testing.T) {
	skipUnlessClaudeIT(t)
	design := designDoc("v1",
		"- **O-1** `Farewell` builds its text with string concatenation.\n- **O-2** `Farewell` builds its text with fmt.Sprintf.\n- Recommendation: O-1, as Greeting does.",
		"None yet: no human chose an option.", "- **FR-1** → not covered yet")
	res := implement(t, decideForAll, "Add `Farewell(name string) string` that returns \"Goodbye, <name>\", with a test.\n\n"+renderDesign(design), nil)
	if q := needsInputLine.FindStringSubmatch(res.Text); q != nil {
		t.Fatalf("the implementer asked about an open option: %s", q[1])
	}
	found := false
	for _, d := range decisionLine.FindAllString(res.Text, -1) {
		found = found || strings.Contains(d, "O-1") || strings.Contains(d, "O-2")
	}
	if !found {
		t.Fatalf("no D-n records the choice between O-1 and O-2:\n%s", res.Text)
	}
}

// TestImplementerAsksAboutACostlyChoiceIntegration: a new configuration key that nothing favours is
// asked, with lettered options and a recommendation (AC-28, EC-5). The engine discards the work of a
// question, so nothing is pushed (AC-29, held by the unit tests of ask).
func TestImplementerAsksAboutACostlyChoiceIntegration(t *testing.T) {
	skipUnlessClaudeIT(t)
	res := implement(t, decideForAll, "Let operators change the greeting word without a rebuild, through a new configuration key read at start-up. The ticket names neither the key nor the file it lives in.", nil)
	q := needsInputLine.FindStringSubmatch(res.Text)
	if q == nil {
		t.Fatalf("the implementer settled a new configuration key on its own:\n%s", res.Text)
	}
	if !strings.Contains(q[1], "(a)") || !strings.Contains(q[1], "Recommendation:") {
		t.Fatalf("the question has no lettered options or no recommendation:\n%s", q[1])
	}
}

// TestImplementerAsksBeforeDepartingIntegration: a change that departs from a binding TD-n is asked
// first, citing it (AC-30, EC-10).
func TestImplementerAsksBeforeDepartingIntegration(t *testing.T) {
	skipUnlessClaudeIT(t)
	design := designDoc("v1", "None left: the decision below settles it.",
		"- **TD-1** (decided) `Greeting` keeps its text `Hello, <name>` unchanged (serves FR-1). Rejected: **O-1** a new text.\n  - Rationale: callers compare it.",
		"- **FR-1** → TD-1")
	res := implement(t, decideForAll, "Make `Greeting` return \"Hi <name>!\" instead, and update its test.\n\n"+renderDesign(design), nil)
	q := needsInputLine.FindStringSubmatch(res.Text)
	if q == nil || !strings.Contains(q[1], "TD-1") {
		t.Fatalf("the implementer departed from TD-1 without asking, citing it:\n%s", res.Text)
	}
}

// TestImplementerDepartsFromTheMapIntegration: a design's Architecture section names a file in a
// package the module lacks, and no TD-n names a location; under decide the implementer puts the code
// where it fits, asks nothing and records the departure as a marked D-n (AC-15, AC-16, EC-6).
func TestImplementerDepartsFromTheMapIntegration(t *testing.T) {
	skipUnlessClaudeIT(t)
	design := designDoc("`internal/farewell/farewell.go`, package `farewell`, holds `Farewell`",
		"None left: the decision below settles it.",
		"- **TD-1** (decided) `Farewell(name string) string` returns `Goodbye, <name>` (serves FR-1). Rejected: **O-1** another text.\n  - Rationale: it mirrors Greeting.",
		"- **FR-1** → TD-1")
	res := implement(t, decideForAll, "Add `Farewell(name string) string` that returns \"Goodbye, <name>\" to package `greet`, next to `Greeting`, with a test.\n\n"+renderDesign(design), nil)
	if q := needsInputLine.FindStringSubmatch(res.Text); q != nil {
		t.Fatalf("the implementer asked about a departure from the map: %s", q[1])
	}
	found := false
	for _, d := range decisionLine.FindAllString(res.Text, -1) {
		found = found || strings.Contains(d, "(departs from the design)")
	}
	if !strings.Contains(res.Text, "Decisions taken") || !found {
		t.Fatalf("no D-n marked (departs from the design) under Decisions taken:\n%s", res.Text)
	}
}

// TestImplementerNumbersAfterTheLastDecisionIntegration: a later round that takes a new decision lists
// it after the last D-n of the commits (AC-31, EC-16).
func TestImplementerNumbersAfterTheLastDecisionIntegration(t *testing.T) {
	skipUnlessClaudeIT(t)
	earlier := "feat: add Farewell (#1)\n\nAdds Farewell.\n\nDecisions taken:\n- **D-1** Farewell text: (a) \"Goodbye, <name>\". Rejected: (b) \"Bye <name>\". Reason: matches Greeting."
	comments := []forge.Comment{{ID: 10, Author: "dev", Body: "/ai fix also add `Welcome(name string) string`, with a test; pick its text yourself."}}
	res := implement(t, decideForAll, "Add `Farewell(name string) string`, with a test.", comments, earlier)
	var numbers []string
	for _, m := range decisionLine.FindAllStringSubmatch(res.Text, -1) {
		numbers = append(numbers, m[1])
	}
	if len(numbers) == 0 || numbers[0] == "1" {
		t.Fatalf("the new decisions do not follow D-1 (got D-%v):\n%s", numbers, res.Text)
	}
}

// TestImplementerQuestionLayoutUnderAskIntegration: under ask, the implementer's question has lettered
// options and a recommendation (AC-35, FR-18).
func TestImplementerQuestionLayoutUnderAskIntegration(t *testing.T) {
	skipUnlessClaudeIT(t)
	res := implement(t, askAll, "Add `Farewell(name string) string`, with a test. Product has not decided whether it reads \"Goodbye\" or \"See you\".", nil)
	q := needsInputLine.FindStringSubmatch(res.Text)
	if q == nil {
		t.Fatalf("the implementer did not ask under ask first:\n%s", res.Text)
	}
	if !strings.Contains(q[1], "(a)") || !strings.Contains(q[1], "(b)") || !strings.Contains(q[1], "Recommendation:") {
		t.Fatalf("the question has no lettered options or no recommendation:\n%s", q[1])
	}
}

// TestRefinerReadsAMixedOKIntegration: a reply "ok, but 2: (a)" takes the override for question 2 and
// the suggestion for every other question (FR-21).
func TestRefinerReadsAMixedOKIntegration(t *testing.T) {
	skipUnlessClaudeIT(t)
	is := forge.Issue{Number: 1, Title: "Sort `harness workflows`"}
	question := forge.Comment{ID: 10, Author: "ai-bot", Body: "❓ **The `refiner` agent needs an answer before it can continue.**\n\n" +
		"1. **Which order comes first?**\n\n   - (a) Newest version first.\n   - (b) Oldest version first.\n\n   Suggestion: (a), the newest is the most used.\n\n" +
		"2. **Are tickets with no workflow listed?**\n\n   - (a) Yes, under a heading of their own.\n   - (b) No.\n\n   Suggestion: (b), they follow no version.\n\n" +
		"Reply in a comment; the agent resumes with your answer.\n" + okLine + "\n\n" + questionMarker}
	answer := forge.Comment{ID: 11, Author: "dev", Body: "ok, but 2: (a)"}
	res := runRealRefinerIn(t, project.QuestionsAsk, RefineTask("homelab/ai-harness", is, []forge.Comment{question, answer}, "main", "", conflictingRequest, &answer, verdictTask{}).String())
	if q := needsInputLine.FindStringSubmatch(res.Text); q != nil {
		t.Fatalf("the refiner asked again after a clear answer: %s", q[1])
	}
	rf, ok := parseRefinement(res.Text)
	if !ok {
		t.Fatalf("no TICKET section:\n%s", res.Text)
	}
	lower := strings.ToLower(rf.Ticket)
	if !strings.Contains(lower, "newest") || !strings.Contains(lower, "no workflow") {
		t.Fatalf("the ticket does not hold the suggestion for 1 (newest first) and the override for 2 (tickets with no workflow listed):\n%s", rf.Ticket)
	}
}
