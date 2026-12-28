package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// FR-4, NFR-2, EC-3, EC-6: a text directory lies outside the checkout, mode 0700, its files 0600, each
// run's its own; Remove deletes it whole.
func TestTextDir(t *testing.T) {
	tmp := t.TempDir()
	checkout := t.TempDir()
	a, err := NewTextDir(tmp, checkout)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewTextDir(tmp, checkout)
	if err != nil {
		t.Fatal(err)
	}
	if a.Path() == b.Path() || filepath.Dir(a.Path()) != tmp || !strings.HasPrefix(filepath.Base(a.Path()), TextDirPrefix) {
		t.Fatalf("dirs %s and %s; want two new %s* directories of %s", a.Path(), b.Path(), TextDirPrefix, tmp)
	}
	if info, err := os.Stat(a.Path()); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v, %v; want 0700", info.Mode().Perm(), err)
	}
	path, err := a.Write("part-1.md", "the whole text")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "the whole text" {
		t.Fatalf("file %q, %v", got, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v, %v; want 0600", info.Mode().Perm(), err)
	}
	for _, bad := range []string{"", "../x", "a/b", ".hidden"} {
		if _, err := a.Write(bad, "x"); err == nil {
			t.Errorf("Write(%q) succeeded; want a refusal", bad)
		}
	}
	if err := a.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.Path()); !os.IsNotExist(err) {
		t.Errorf("dir after Remove: %v; want it gone", err)
	}
	if _, err := os.Stat(b.Path()); err != nil {
		t.Errorf("the other run's dir after Remove: %v; want it kept", err)
	}
	if err := (TextDir{}).Remove(); err != nil {
		t.Errorf("Remove of no dir: %v", err)
	}
}

// EC-3, AC-9: with the temporary directory inside the checkout, the texts go to /tmp.
func TestTextDirOutsideTheCheckout(t *testing.T) {
	checkout := t.TempDir()
	d, err := NewTextDir(filepath.Join(checkout, ".tmp"), checkout)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Remove() }()
	if filepath.Dir(d.Path()) != "/tmp" {
		t.Errorf("dir %s; want it in /tmp", d.Path())
	}
}

// EC-4: a directory that cannot be made is an error.
func TestTextDirUnwritable(t *testing.T) {
	if _, err := NewTextDir(filepath.Join(t.TempDir(), "missing"), t.TempDir()); err == nil {
		t.Error("NewTextDir in a missing directory succeeded")
	}
}

// NFR-3: the sweep removes the text directories left behind before the cutoff, and keeps the newer
// ones and the engine's other files.
func TestSweepTextDirs(t *testing.T) {
	tmp := t.TempDir()
	checkout := t.TempDir()
	old, err := NewTextDir(tmp, checkout)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Write("a.md", "x"); err != nil {
		t.Fatal(err)
	}
	fresh, err := NewTextDir(tmp, checkout)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(tmp, "ai-harness-hook-1")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	long := now.Add(-48 * time.Hour)
	for _, p := range []string{old.Path(), other} {
		if err := os.Chtimes(p, long, long); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := SweepTextDirs(tmp, checkout, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(removed, []string{old.Path()}) {
		t.Errorf("removed %v; want only %s", removed, old.Path())
	}
	for _, kept := range []string{fresh.Path(), other} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s: %v; want it kept", kept, err)
		}
	}
}

// matchesEngineDenied reports whether a Read of path matches one of the Read rules of rules.
func matchesEngineDenied(t *testing.T, rules []string, path string) bool {
	t.Helper()
	for _, r := range rules {
		pattern, ok := strings.CutPrefix(r, "Read(/")
		if !ok || !strings.HasPrefix(pattern, "/") {
			continue
		}
		pattern = strings.TrimSuffix(pattern, ")")
		if dirPattern, ok := strings.CutSuffix(pattern, "/**"); ok {
			if m, _ := filepath.Match(dirPattern, filepath.Dir(path)); m {
				return true
			}
			continue
		}
		if m, _ := filepath.Match(pattern, path); m {
			return true
		}
	}
	return false
}

// NFR-2, AC-15: the engine's files of a call, files and directories, are refused in /tmp and in the
// temporary directory a call uses; the full texts are not, and their directory is allowed to Read.
func TestTextRules(t *testing.T) {
	other := t.TempDir()
	denied := engineTempDenied(other)
	for _, tmp := range []string{"/tmp", other} {
		for _, p := range []string{tmp + "/ai-harness-123", tmp + "/ai-harness-hook-4/settings.json", tmp + "/ai-harness-hook-4/tmp"} {
			if !matchesEngineDenied(t, denied, p) {
				t.Errorf("Read of %s is not refused", p)
			}
		}
		if p := tmp + "/" + TextDirPrefix + "9/the-discussion-0123456789ab.md"; matchesEngineDenied(t, denied, p) {
			t.Errorf("Read of the full text %s is refused", p)
		}
	}
	if !slices.Equal(engineTempDenied(""), engineDenied) || !slices.Equal(engineTempDenied("/tmp"), engineDenied) {
		t.Error("the rules of /tmp or of no directory add to engineDenied")
	}

	texts := filepath.Join(other, TextDirPrefix+"1")
	req := Request{Agent: Agent{Name: "a", Model: "m", MaxTurns: 1, Allow: []string{"Read(src/**)"}}, Texts: texts}
	req.Delegation = Delegation{On: true, M2: "m2", MaxTurns: 3}
	args := Args(req, InputFiles{Tmp: other, Agents: "agents-file"})
	want := "Read(/" + texts + "/**)"
	if !slices.Contains(flagValues(args, "--allowedTools"), want) {
		t.Errorf("--allowedTools lacks %s: %v", want, flagValues(args, "--allowedTools"))
	}
	deny := flagValues(args, "--disallowedTools")
	for _, r := range tempDenied(other) {
		if !slices.Contains(deny, r) {
			t.Errorf("--disallowedTools lacks %s", r)
		}
	}
	scout := subagents(t, req)[SubagentScout]
	if !slices.Contains(scout.Tools, want) {
		t.Errorf("the scout's tools lack %s: %v", want, scout.Tools)
	}
	if args := Args(Request{Agent: req.Agent}, InputFiles{}); slices.ContainsFunc(flagValues(args, "--allowedTools"), func(r string) bool { return strings.Contains(r, TextDirPrefix) }) {
		t.Error("a call without texts gets a rule for them")
	}
}

// #658 AC-3, AC-4, TD-2: a call with full texts refuses Write and Edit on their directory, as given and
// with its links resolved, with subagents too, and holds no rule that refuses Read or Grep there. A call
// without them gets no such rule.
func TestTextRulesRefuseWrites(t *testing.T) {
	target := filepath.Join(t.TempDir(), TextDirPrefix+"1")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), TextDirPrefix+"2")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	a := Agent{Name: "implementer", Model: "m", MaxTurns: 1, Allow: []string{"Read", "Write", "Edit", "Bash"}}
	tests := map[string]struct {
		req  Request
		dirs []string
	}{
		"a directory":     {Request{Agent: a, Texts: target}, []string{target}},
		"through a link":  {Request{Agent: a, Texts: link}, []string{link, target}},
		"with subagents":  {Request{Agent: a, Texts: target, Delegation: Delegation{On: true, M2: "m2", MaxTurns: 3}}, []string{target}},
		"no texts at all": {Request{Agent: a}, nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			args := Args(tt.req, InputFiles{Agents: "agents-file"})
			allow, deny := flagValues(args, "--allowedTools"), flagValues(args, "--disallowedTools")
			var want []string
			for _, d := range tt.dirs {
				if !slices.Contains(allow, "Read(/"+d+"/**)") {
					t.Errorf("Read of %s is not allowed: %v", d, allow)
				}
				if matchesEngineDenied(t, deny, d+"/ci-log-1-test.log") {
					t.Errorf("Read of a log in %s is refused", d)
				}
				want = append(want, "Write(/"+d+"/**)", "Edit(/"+d+"/**)")
			}
			var got []string
			for _, r := range deny {
				if strings.Contains(r, TextDirPrefix) {
					got = append(got, r)
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("deny rules on the texts = %v, want %v", got, want)
			}
		})
	}
}

// #548 FR-3, EC-1, EC-2: CheckTextFile passes a regular file, an empty one included, and fails a
// missing path, a directory (which holds as root too) and a file its owner cannot read.
func TestCheckTextFile(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		path string
		ok   bool
	}{
		{"a regular file", write("a.md", "text", 0o600), true},
		{"an empty file", write("empty.md", "", 0o600), true},
		{"a missing path", filepath.Join(dir, "missing.md"), false},
		{"a directory", sub, false},
	}
	if os.Getuid() != 0 { // root reads a file whatever its mode
		tests = append(tests, struct {
			name string
			path string
			ok   bool
		}{"an unreadable file", write("locked.md", "text", 0o000), false})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := CheckTextFile(tt.path); (err == nil) != tt.ok {
				t.Errorf("CheckTextFile(%s) = %v; want ok %t", tt.path, err, tt.ok)
			}
		})
	}
}
