package agent

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// #831, NFR-2 of #808: on the command line of an agent with bare Write and Edit, deny rules refuse both on
// every file the engine puts in the temporary directory for a call, a new one included, in /tmp and in the
// directory the call uses, by each of its names. They leave the call's own temporary directory alone.
func TestArgsRefuseWritesOfTheEnginesFiles(t *testing.T) {
	target, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", link)

	// The files as the engine writes them, by their path in the temporary directory.
	req := Request{Agent: Agent{Name: "implementer", Model: "m", MaxTurns: 1, Allow: []string{"Read", "Write", "Edit", "Bash"}},
		Dir: t.TempDir(), StopHook: &StopHook{Mode: HookChecks, Checks: []string{"true"}}}
	in, remove, err := writeInputFiles(req, "")
	if err != nil {
		t.Fatal(err)
	}
	defer remove()
	h, err := writeHookFiles(context.Background(), req, "/bin/harness", &HookSandbox{CommandTimeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	defer h.remove()
	c, err := RegisterCommand(h.dir, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeWhole(c.request(), MemoryStopRequest{}); err != nil {
		t.Fatal(err)
	}
	if err := WriteCommandStop(h.dir, CommandStop{}); err != nil {
		t.Fatal(err)
	}
	callDir := filepath.Base(h.dir)
	refused := []string{filepath.Base(in.Prompt), RunDirPrefix + "1/policy.json",
		filepath.Join(callDir, hookLockFile), filepath.Join(callDir, "state.json.tmp"), filepath.Join(callDir, runningPrefix+"x.json"), filepath.Join(callDir, stopRecordPrefix+"x.json")}
	entries, err := os.ReadDir(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if p := filepath.Join(h.dir, e.Name()); p != h.tmp {
			refused = append(refused, filepath.Join(callDir, e.Name()))
		}
	}
	if len(entries) != 9 { // settings, hook, state, sandbox, prefix, tmp, registration, request, record
		t.Fatalf("the call's directory holds %v", entries)
	}
	allowed := []string{filepath.Join(callDir, "tmp/notes.md"), filepath.Join(callDir, "tmp/command-run-x.json"), filepath.Join(callDir, "tmp/a/sandbox.json")}

	deny := flagValues(Args(req, in), "--disallowedTools")
	s := ruleScope{checkout: "/work/repo", home: "/home/u"}
	for _, tmp := range []string{"/tmp", link, target} {
		for _, tool := range []string{"Write", "Edit"} {
			// The engine's checks run with a TMPDIR in its run directory, which is refused with all it holds,
			// this test's directories included: a rule that covers tmp itself says nothing of the files in it.
			// For /tmp, which no rule may cover, every rule counts.
			deny := slices.DeleteFunc(slices.Clone(deny), func(r string) bool {
				return tmp != "/tmp" && s.covered(t, []string{r}, tool, tmp)
			})
			for _, f := range refused {
				if p := filepath.Join(tmp, f); !s.covered(t, deny, tool, p) {
					t.Errorf("%s of %s is not refused", tool, p)
				}
			}
			for _, f := range allowed {
				if p := filepath.Join(tmp, f); s.covered(t, deny, tool, p) {
					t.Errorf("%s of %s is refused", tool, p)
				}
			}
		}
	}
}
