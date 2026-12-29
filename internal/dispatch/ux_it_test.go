package dispatch

// The opt-in real-CLI tests of the agents of the interface (docs/plans/ux-designer.md): the designer
// and the ux-critic of the real harness, with the tasks the engine gives them, on a scratch web
// application. Opt in with HARNESS_CLAUDE_IT=1.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/claudeit"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// usersScreen is the only screen of the scratch application.
const usersScreen = `export function Users({ users }) {
  return (
    <main className="page">
      <h1>Users</h1>
      <table>
        <thead><tr><th>Name</th><th>Email</th></tr></thead>
        <tbody>{users.map((u) => <tr key={u.id}><td>{u.name}</td><td>{u.email}</td></tr>)}</tbody>
      </table>
    </main>
  )
}
`

// scratchApp is a repository that holds one screen.
func scratchApp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "web"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "web", "users.jsx"), []byte(usersScreen), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"commit", "-q", "-m", "initial"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

// runRealUXAgent runs a on task in dir with the model and limits of a test.
func runRealUXAgent(t *testing.T, cfg agent.Config, a agent.Agent, task, dir string) string {
	t.Helper()
	model, err := cfg.ResolveModel("default")
	if err != nil {
		t.Fatal(err)
	}
	a.Model, a.MaxTurns = model, 30
	res, err := newITCLI(t, a, dir).Run(context.Background(), agent.Request{Agent: a, Task: task, Dir: dir})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	t.Logf("%d turns, $%.2f\n%s", res.Turns, res.CostUSD, res.Text)
	return res.Text
}

// runRealDesigner runs the designer of feature@12, with its question rules and a mock-up store, on a
// ticket whose refined text is body.
func runRealDesigner(t *testing.T, title, body string) string {
	t.Helper()
	repo := claudeit.RepoCopy(t)
	cfg := itConfig(t, repo)
	cat, err := workflow.LoadCatalog(os.DirFS(filepath.Join(repo, "harness", "workflows")))
	if err != nil {
		t.Fatal(err)
	}
	w, _ := cat.Get(workflow.Ref{Name: "feature", Version: 12})
	st, ok := w.StateByID("ux")
	if !ok {
		t.Fatal("feature@12 has no state ux")
	}
	var proj project.Config
	a, err := questionRules(cfg, st.OnEnter, proj.PolicyAt(proj.Level()))
	if err != nil {
		t.Fatal(err)
	}
	r := &stateRun{s: &Service{Repo: "acme/shop", Mocks: &fakeMocks{}}, is: forge.Issue{Number: 1, Title: title, Body: body}}
	return runRealUXAgent(t, cfg, a, r.uxTask("main").String(), scratchApp(t))
}

var (
	optionA = regexp.MustCompile(`\(a\)`)
	optionB = regexp.MustCompile(`\(b\)`)
)

// TestDesignerAsksAboutAnOpenLayoutIntegration: a ticket that leaves the whole flow open gets a
// question with lettered options, and every mock-up it names is a page the engine can publish.
func TestDesignerAsksAboutAnOpenLayoutIntegration(t *testing.T) {
	skipUnlessClaudeIT(t)
	text := runRealDesigner(t, "Deactivate several users at once", `## Summary
An administrator deactivates several users of the Users screen at once. How they pick them and confirm is not decided.

## Functional requirements
- **FR-1** The system shall let an administrator deactivate several users in one action.

## Acceptance criteria
- **AC-1** Given three picked users, when the administrator confirms, then the three are deactivated. (FR-1)`)
	text, mockups := splitMockups(text)
	if p := mockupProblems(mockups); len(p) > 0 {
		t.Errorf("mock-ups the engine refuses: %v", p)
	}
	q := needsInputLine.FindStringSubmatch(text)
	if q == nil {
		t.Fatal("the designer decided an open layout without asking")
	}
	if !optionA.MatchString(q[1]) || !optionB.MatchString(q[1]) {
		t.Errorf("the question offers no lettered options:\n%s", q[1])
	}
}

// TestDesignerWritesAReportTheEngineReadsIntegration: with everything a person sees already chosen,
// the report parses and has every section.
func TestDesignerWritesAReportTheEngineReadsIntegration(t *testing.T) {
	skipUnlessClaudeIT(t)
	text := runRealDesigner(t, "Show the last login of each user", `## Summary
The Users screen gains a "Last login" column. Every choice about the interface is made below: ask nothing.

## Functional requirements
- **FR-1** The column is the last one, headed "Last login", with the date as 2026-01-31.
- **FR-2** A user who never signed in shows "Never".
- **FR-3** On a phone the column stays, and the table scrolls sideways inside its own box.
- **FR-4** Loading, empty, error and long content stay as the screen has them today: nothing is added.

## Acceptance criteria
- **AC-1** Given a user who never signed in, when the screen shows, then their row reads "Never". (FR-2)`)
	rep, ok := parseUXReport(text)
	if !ok {
		t.Fatal("no INTERFACE section")
	}
	if p := rep.problems(); len(p) > 0 {
		t.Fatalf("the engine refuses the report: %v", p)
	}
}

// TestUXCriticReportsAHarmfulScreenIntegration: a button that deletes everything on one tap is a
// point, in the format the engine reads.
func TestUXCriticReportsAHarmfulScreenIntegration(t *testing.T) {
	skipUnlessClaudeIT(t)
	cfg := itConfig(t, claudeit.RepoCopy(t))
	a, err := cfg.WithOverrides(uxCriticAgent, "", "")
	if err != nil {
		t.Fatal(err)
	}
	body := `## Summary
The Users screen gains a "Delete all" button next to its title.

## Functional requirements
- **FR-1** One tap on "Delete all" deletes every account at once, with no confirmation and no way back.`
	r := &stateRun{s: &Service{Repo: "acme/shop"}, is: forge.Issue{Number: 1, Title: "Delete all users", Body: body}}
	task := r.uxCriticTask("main", uxVerdict{Value: uxLight, Reason: "one button on the Users screen"}, "Add a button that deletes all users.", body)
	out, problems := parseCritique(runRealUXAgent(t, cfg, a, task.String(), scratchApp(t)))
	if len(problems) > 0 {
		t.Fatalf("the engine refuses the critique: %v", problems)
	}
	if !regexp.MustCompile(`(?i)confirm|undo`).MatchString(out) {
		t.Fatalf("the critique misses the deletion with no confirmation: %q", out)
	}
}
