package onboard

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// planVersion is a release whose engine can decide whether work is due.
const planVersion = "v0.22.0"

var planRunners = project.Runners{
	Agent: project.Runner{RunsOn: []string{"big"}, Container: "golang:1.27", Setup: []string{"make tools"}},
	Sync:  project.Runner{RunsOn: []string{"small"}, Container: "alpine:3"},
}

// onBothPlatforms runs the test on the agents workflow rendered for each platform.
func onBothPlatforms(t *testing.T, version string, test func(t *testing.T, src string)) {
	t.Helper()
	for _, p := range []forge.Platform{forge.NewMemory(workflow.ExclusiveScopes), githubLike{}} {
		t.Run(p.Kind(), func(t *testing.T) {
			test(t, renderVersion(t, p, planRunners, version)[p.CIDir()+"/workflows/agents.yaml"])
		})
	}
}

// AC-11, AC-12: the decision runs on the sync runner with only what its rules read, and `dispatch`,
// which needs it, stays on the agent runner as it was.
func TestTheDecisionJobRunsOnTheSyncRunner(t *testing.T) {
	onBothPlatforms(t, planVersion, func(t *testing.T, src string) {
		jobs := parseJobs(t, src)
		plan, dispatch := jobs["plan"], jobs["dispatch"]
		if len(jobs) != 2 || plan.RunsOn != "small" || plan.Container != "alpine:3" {
			t.Errorf("%d jobs, plan runs on %v in %v", len(jobs), plan.RunsOn, plan.Container)
		}
		if dispatch.RunsOn != "big" || dispatch.Container != "golang:1.27" || dispatch.Needs != "plan" || dispatch.Timeout != 55 {
			t.Errorf("dispatch: runs on %v in %v, needs %v, %d minutes", dispatch.RunsOn, dispatch.Container, dispatch.Needs, dispatch.Timeout)
		}
		if plan.Timeout != 10 || plan.Outputs["due"] != "${{ steps.decide.outputs.due }}" {
			t.Errorf("plan: %d minutes, outputs %v", plan.Timeout, plan.Outputs)
		}
		if got, want := plan.stepNames(), []string{"Install the harness", "Fetch the project config", "Decide whether work is due", "Remove the checkout"}; !slices.Equal(got, want) {
			t.Fatalf("plan steps = %v, want %v", got, want)
		}
		total := 0
		for _, s := range plan.Steps[:3] {
			if s.Timeout == 0 {
				t.Errorf("the step %q has no limit", s.Name)
			}
			total += s.Timeout
		}
		if total >= plan.Timeout {
			t.Errorf("the steps may take %d minutes, the job %d", total, plan.Timeout)
		}
		// The default branch, at depth 1: `harness clone` reads no other.
		if run := plan.Steps[1].Run; !strings.Contains(run, `harness clone --depth 1 "$checkout"`) {
			t.Errorf("the checkout: %s", run)
		}
		if s := plan.Steps[2]; s.ID != "decide" || !strings.Contains(s.Run, `harness dispatch --plan --issue "${{ github.event.issue.number || github.event.pull_request.number }}" >> "$GITHUB_OUTPUT"`) {
			t.Errorf("the decision step: %+v", s)
		}

		// Every variable of the decision is one of dispatch's, with the same value; the others are the
		// Claude credential, its installer and the mock-up store.
		for name, value := range plan.Env {
			if dispatch.Env[name] != value {
				t.Errorf("%s = %q, and %q in dispatch", name, value, dispatch.Env[name])
			}
		}
		for _, name := range []string{"HARNESS_ALLOWED_USERS", "HARNESS_PAUSED"} {
			if plan.Env[name] == "" {
				t.Errorf("the decision does not get %s", name)
			}
		}
		for name := range dispatch.Env {
			_, given := plan.Env[name]
			withheld := strings.HasPrefix(name, "HARNESS_MOCKS_") || name == "HARNESS_INSTALL_CLAUDE" || name == "CLAUDE_CODE_OAUTH_TOKEN"
			if given == withheld {
				t.Errorf("%s: given to the decision %t, want %t", name, given, !withheld)
			}
		}
		for _, s := range plan.Steps {
			for name := range s.Env {
				if name != DownloadTokenSecret {
					t.Errorf("the step %q gets %s", s.Name, name)
				}
			}
		}
	})
}

// AC-13: when each job starts.
func TestWhenTheAgentJobStarts(t *testing.T) {
	const bot, person = "ai-bot", "dev"
	tests := map[string]struct {
		event, sender string
		result, due   string // of the decision, when it is not skipped
		cancelled     bool   // the run
		plan, want    bool   // whether each job starts
	}{
		"work is due":                         {event: "issue_comment", sender: person, result: "success", due: "true", plan: true, want: true},
		"nothing is due":                      {event: "issues", sender: person, result: "success", due: "false", plan: true},
		"the decision failed":                 {event: "issues", sender: person, result: "failure", plan: true, want: true},
		"the decision ran out of time":        {event: "issues", sender: person, result: "cancelled", plan: true, want: true},
		"the run is cancelled":                {event: "issues", sender: person, result: "cancelled", cancelled: true, plan: true},
		"the bot's label change":              {event: "issues", sender: bot, result: "success", due: "true", plan: true, want: true},
		"a pull request the bot merged":       {event: "pull_request_target", sender: bot, result: "success", due: "true", plan: true, want: true},
		"the bot's own comment":               {event: "issue_comment", sender: bot},
		"the bot's own line comment":          {event: "pull_request_review_comment", sender: bot},
		"the bot's own review":                {event: "pull_request_review", sender: bot},
		"a person's review, nothing to do":    {event: "pull_request_review", sender: person, result: "success", due: "false", plan: true},
		"a person's line comment, work to do": {event: "pull_request_review_comment", sender: person, result: "success", due: "true", plan: true, want: true},
	}
	onBothPlatforms(t, planVersion, func(t *testing.T, src string) {
		jobs := parseJobs(t, src)
		// Without a status function, the platform adds success(), and a failed decision holds dispatch back.
		if !strings.Contains(jobs["dispatch"].If, "cancelled()") {
			t.Errorf("the condition of dispatch has no status function: %s", jobs["dispatch"].If)
		}
		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				vars := map[string]string{"github.event_name": tt.event, "github.event.sender.login": tt.sender, "vars.HARNESS_BOT_LOGIN": bot}
				if got := truthy(evaluate(t, jobs["plan"].If, vars, tt.cancelled)); got != tt.plan {
					t.Fatalf("the decision starts = %t, want %t", got, tt.plan)
				}
				vars["needs.plan.result"], vars["needs.plan.outputs.due"] = tt.result, tt.due
				if !tt.plan {
					vars["needs.plan.result"] = "skipped"
				}
				if got := truthy(evaluate(t, jobs["dispatch"].If, vars, tt.cancelled)); got != tt.want {
					t.Errorf("dispatch starts = %t, want %t", got, tt.want)
				}
			})
		}
	})
}

// AC-14, AC-15: the issue events of a ticket share a group, and every other event has its own.
func TestConcurrencyGroups(t *testing.T) {
	event := func(name, run string, ids ...string) map[string]string {
		vars := map[string]string{"github.event_name": name, "github.run_id": run}
		for i := 0; i < len(ids); i += 2 {
			vars["github.event."+ids[i]] = ids[i+1]
		}
		return vars
	}
	tests := map[string]struct {
		a, b map[string]string
		same bool
	}{
		"two label changes of a ticket":     {event("issues", "100", "issue.number", "7"), event("issues", "101", "issue.number", "7"), true},
		"label changes of two tickets":      {event("issues", "100", "issue.number", "7"), event("issues", "101", "issue.number", "8"), false},
		"two comments of a ticket":          {event("issue_comment", "100", "issue.number", "7", "comment.id", "1"), event("issue_comment", "101", "issue.number", "7", "comment.id", "2"), false},
		"two comments, no run id yet":       {event("issue_comment", "", "issue.number", "7", "comment.id", "1"), event("issue_comment", "", "issue.number", "7", "comment.id", "2"), false},
		"a comment and a label change":      {event("issue_comment", "100", "issue.number", "7", "comment.id", "1"), event("issues", "101", "issue.number", "7"), false},
		"a run id equal to a ticket number": {event("pull_request_target", "7", "pull_request.number", "7"), event("issues", "101", "issue.number", "7"), false},
		"two reviews of a pull request":     {event("pull_request_review", "100", "pull_request.number", "9", "review.id", "1"), event("pull_request_review", "101", "pull_request.number", "9", "review.id", "2"), false},
		"a review and its line comment":     {event("pull_request_review", "100", "pull_request.number", "9", "review.id", "1"), event("pull_request_review_comment", "101", "pull_request.number", "9", "comment.id", "1"), false},
		"a pull request closed twice":       {event("pull_request_target", "100", "pull_request.number", "9"), event("pull_request_target", "101", "pull_request.number", "9"), false},
	}
	// The group needs nothing of the engine: an older release gets it too (TD-6).
	for _, version := range []string{LastWithoutPlan, planVersion} {
		onBothPlatforms(t, version, func(t *testing.T, src string) {
			var doc struct {
				Concurrency struct {
					Group  string `yaml:"group"`
					Cancel *bool  `yaml:"cancel-in-progress"`
				} `yaml:"concurrency"`
			}
			if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
				t.Fatal(err)
			}
			if c := doc.Concurrency.Cancel; c == nil || *c {
				t.Error("a newer event may cancel a run in progress")
			}
			for name, tt := range tests {
				a, b := evaluate(t, doc.Concurrency.Group, tt.a, false), evaluate(t, doc.Concurrency.Group, tt.b, false)
				if (a == b) != tt.same {
					t.Errorf("%s: groups %v and %v, want the same: %t", name, a, b, tt.same)
				}
			}
			if got := evaluate(t, doc.Concurrency.Group, tests["two label changes of a ticket"].a, false); got != "agents-issue-7" {
				t.Errorf("the group of a ticket's issue events = %v", got)
			}
		})
	}
}

// AC-15 of #743: the agents workflow of this repository, which is not generated, has the group of the generated one.
func TestThisRepositoryHasTheConcurrencyGroup(t *testing.T) {
	block := func(src string) (any, bool) {
		var doc map[string]any
		if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
			t.Fatal(err)
		}
		c, ok := doc["concurrency"]
		return c, ok
	}
	own, err := os.ReadFile(filepath.Join("..", "..", ".gitea", "workflows", "agents.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := block(string(own))
	if !ok {
		t.Skip(".gitea/workflows/agents.yaml has no concurrency group on this branch yet: apply the CI handoff of #743")
	}
	want, ok := block(renderVersion(t, forge.NewMemory(workflow.ExclusiveScopes), planRunners, planVersion)[".gitea/workflows/agents.yaml"])
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("concurrency = %v, want the generated workflow's: %v", got, want)
	}
}

// AC-16: the workflow of a release without the decision mode has no trace of it.
func TestAnOlderReleaseHasNoDecisionJob(t *testing.T) {
	onBothPlatforms(t, LastWithoutPlan, func(t *testing.T, src string) {
		jobs := parseJobs(t, src)
		if ids := slices.Collect(maps.Keys(jobs)); !slices.Equal(ids, []string{"dispatch"}) || jobs["dispatch"].Needs != nil {
			t.Fatalf("jobs %v, dispatch needs %v", ids, jobs["dispatch"].Needs)
		}
		for _, word := range []string{"plan", "decide", "decision", "needs."} {
			if strings.Contains(src, word) {
				t.Errorf("the file names %q", word)
			}
		}
		vars := map[string]string{"github.event_name": "issue_comment", "github.event.sender.login": "ai-bot", "vars.HARNESS_BOT_LOGIN": "ai-bot"}
		if truthy(evaluate(t, jobs["dispatch"].If, vars, false)) {
			t.Error("the bot's own comment starts a dispatch")
		}
	})
}

// The decision job's steps work on a runner that keeps its files, and hand the answer to the workflow.
func TestTheDecisionStepsRunTwiceOnOneRunner(t *testing.T) {
	onBothPlatforms(t, planVersion, func(t *testing.T, src string) {
		root := t.TempDir()
		bin, tmp := filepath.Join(root, "bin"), filepath.Join(root, "tmp")
		installFakeHarness(t, bin, tmp)
		calls, output := filepath.Join(root, "calls"), filepath.Join(root, "output")
		for range 2 {
			runSteps(t, parseJobs(t, src)["plan"].Steps[1:], root, []string{
				"PATH=" + pathWith(bin), "TMPDIR=" + tmp, "CALLS=" + calls, "GITHUB_OUTPUT=" + output,
			})
		}
		if got := readFile(t, output); got != "due=true\ndue=true\n" {
			t.Errorf("the output holds %q", got)
		}
		if got := readFile(t, calls); got != "dispatch\ndispatch\n" {
			t.Errorf("the engine ran %q", got)
		}
		if left := entries(t, tmp); len(left) != 0 {
			t.Errorf("the job left %v behind", left)
		}
	})
}

// evaluate computes an expression of the workflow, with the operators the template uses: ||, &&, ==,
// !=, !, parentheses, strings, format() and cancelled(). A context value that is not in vars is empty.
func evaluate(t *testing.T, expr string, vars map[string]string, cancelled bool) any {
	t.Helper()
	expr = strings.TrimSpace(expr)
	if inner, ok := strings.CutPrefix(expr, "${{"); ok {
		expr = strings.TrimSuffix(inner, "}}")
	}
	e := &evaluator{t: t, tokens: exprToken.FindAllString(expr, -1), vars: vars, cancelled: cancelled}
	if got, want := strings.Join(e.tokens, ""), strings.Join(strings.Fields(expr), ""); got != want {
		t.Fatalf("cannot read the expression %q", expr)
	}
	v := e.or()
	if len(e.tokens) != 0 {
		t.Fatalf("cannot evaluate %q: left %v", expr, e.tokens)
	}
	return v
}

var exprToken = regexp.MustCompile(`'[^']*'|\|\||&&|==|!=|[!(),]|[A-Za-z_][\w.]*`)

type evaluator struct {
	t         *testing.T
	tokens    []string
	vars      map[string]string
	cancelled bool
}

func truthy(v any) bool { return v != "" && v != false }

func (e *evaluator) next() string {
	if len(e.tokens) == 0 {
		e.t.Fatal("the expression ends early")
	}
	tok := e.tokens[0]
	e.tokens = e.tokens[1:]
	return tok
}

func (e *evaluator) accept(tok string) bool {
	if len(e.tokens) == 0 || e.tokens[0] != tok {
		return false
	}
	e.tokens = e.tokens[1:]
	return true
}

func (e *evaluator) or() any {
	v := e.and()
	for e.accept("||") {
		if r := e.and(); !truthy(v) {
			v = r
		}
	}
	return v
}

func (e *evaluator) and() any {
	v := e.compare()
	for e.accept("&&") {
		if r := e.compare(); truthy(v) {
			v = r
		}
	}
	return v
}

func (e *evaluator) compare() any {
	v := e.unary()
	switch {
	case e.accept("=="):
		return v == e.unary()
	case e.accept("!="):
		return v != e.unary()
	}
	return v
}

func (e *evaluator) unary() any {
	if e.accept("!") {
		return !truthy(e.unary())
	}
	if e.accept("(") {
		v := e.or()
		e.expect(")")
		return v
	}
	tok := e.next()
	switch {
	case strings.HasPrefix(tok, "'"):
		return strings.Trim(tok, "'")
	case tok == "cancelled":
		e.expect("(")
		e.expect(")")
		return e.cancelled
	case tok == "format":
		e.expect("(")
		s := fmt.Sprint(e.or())
		for i := 0; e.accept(","); i++ {
			s = strings.ReplaceAll(s, fmt.Sprintf("{%d}", i), fmt.Sprint(e.or()))
		}
		e.expect(")")
		return s
	}
	return e.vars[tok]
}

func (e *evaluator) expect(tok string) {
	if !e.accept(tok) {
		e.t.Fatalf("want %q before %v", tok, e.tokens)
	}
}
