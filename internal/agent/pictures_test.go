package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
)

// ruleScope is where the relative and the home patterns of a tool rule start.
type ruleScope struct{ checkout, home string }

var (
	toolRule = regexp.MustCompile(`^([A-Za-z0-9_]+)(?:\((.+)\))?$`)
	// unknownInPattern is what the matcher does not know in a path pattern: classes, braces, escapes,
	// negations and `..`.
	unknownInPattern = regexp.MustCompile(`[\[\]{}\\!()]|(^|/)\.\.(/|$)`)
)

// matches reports whether the tool rule covers a call of tool on the absolute path, by the CLI's
// gitignore-style patterns: a bare tool name, //absolute, ~/home, and relative to the checkout, where a
// pattern with no slash matches at any depth. A pattern that matches a directory covers what it holds. A
// rule of tool whose form it does not know is an error, never a silent "no" (#665, TD-5).
func (s ruleScope) matches(rule, tool, path string) (bool, error) {
	m := toolRule.FindStringSubmatch(rule)
	if m == nil {
		return false, fmt.Errorf("rule %q: unknown form", rule)
	}
	if m[1] != tool {
		return false, nil
	}
	pattern := m[2]
	if pattern == "" {
		return true, nil
	}
	if unknownInPattern.MatchString(pattern) || strings.HasPrefix(pattern, "~") && !strings.HasPrefix(pattern, "~/") {
		return false, fmt.Errorf("rule %q: unknown pattern", rule)
	}
	root, anyDepth := s.checkout, false
	switch {
	case strings.HasPrefix(pattern, "//"):
		root, pattern = "/", pattern[2:]
	case strings.HasPrefix(pattern, "~/"):
		root, pattern = s.home, pattern[2:]
	case strings.HasPrefix(pattern, "/"):
		pattern = pattern[1:]
	default:
		pattern = strings.TrimPrefix(pattern, "./")
		anyDepth = !strings.Contains(strings.TrimSuffix(pattern, "/"), "/")
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return false, err
	}
	re := patternRegexp(strings.TrimSuffix(pattern, "/"), anyDepth)
	for p := rel; p != "."; p = filepath.Dir(p) {
		if re.MatchString(p) {
			return true, nil
		}
	}
	return false, nil
}

// patternRegexp is the gitignore-style pattern as a regular expression on a relative path.
func patternRegexp(pattern string, anyDepth bool) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	if anyDepth {
		b.WriteString("(?:.*/)?")
	}
	for pattern != "" {
		switch {
		case strings.HasPrefix(pattern, "**/"):
			b.WriteString("(?:.*/)?")
			pattern = pattern[3:]
		case strings.HasPrefix(pattern, "**"):
			b.WriteString(".*")
			pattern = pattern[2:]
		case pattern[0] == '*':
			b.WriteString("[^/]*")
			pattern = pattern[1:]
		case pattern[0] == '?':
			b.WriteString("[^/]")
			pattern = pattern[1:]
		default:
			n := strings.IndexAny(pattern, "*?")
			if n < 0 {
				n = len(pattern)
			}
			b.WriteString(regexp.QuoteMeta(pattern[:n]))
			pattern = pattern[n:]
		}
	}
	return regexp.MustCompile(b.String() + "$")
}

// covered reports whether one of rules covers a call of tool on path; an unknown rule fails the test.
func (s ruleScope) covered(t *testing.T, rules []string, tool, path string) bool {
	t.Helper()
	found := false
	for _, r := range rules {
		ok, err := s.matches(r, tool, path)
		if err != nil {
			t.Errorf("the matcher must learn a form before a rule may use it: %v", err)
		}
		found = found || ok
	}
	return found
}

// TD-5, AC-5: the matcher sees each form that could refuse a picture, and fails on one it does not know.
func TestRuleMatcher(t *testing.T) {
	s := ruleScope{checkout: "/work/repo", home: "/home/u"}
	picture := filepath.Join(s.checkout, PicturesDir, "list-390.png")
	tests := []struct {
		rule, path string
		want, fail bool
	}{
		{rule: "Read", path: picture, want: true},
		{rule: "Read(.harness-pictures/**)", path: picture, want: true},
		{rule: "Read(.harness-pictures)", path: picture, want: true},
		{rule: "Read(./.harness-pictures/*)", path: picture, want: true},
		{rule: "Read(/.harness-pictures/)", path: picture, want: true},
		{rule: "Read(.harness-*/**)", path: picture, want: true},
		{rule: "Read(**/*.png)", path: picture, want: true},
		{rule: "Read(*.png)", path: picture, want: true},
		{rule: "Read(**)", path: picture, want: true},
		{rule: "Read(//work/**)", path: picture, want: true},
		{rule: "Read(//work/repo/.harness-pictures/list-???.png)", path: picture, want: true},
		{rule: "Read(src/**)", path: picture},
		{rule: "Read(src/*.png)", path: picture},
		{rule: "Read(*.html)", path: picture},
		{rule: "Read(//tmp/ai-harness-*/**)", path: picture},
		{rule: "Grep", path: picture},
		{rule: "Bash(git push:*)", path: picture},
		{rule: "Read(~/.claude/**)", path: "/home/u/.claude/.credentials.json", want: true},
		{rule: "Read(~/.claude/**)", path: "/home/other/.claude/x"},
		{rule: "Read(**)", path: "/etc/passwd"},
		{rule: "Read(//tmp/ai-harness-*)", path: "/tmp/ai-harness-hook-1/settings.json", want: true},
		{rule: "Read(//tmp/ai-harness-*)", path: "/tmp/harness-text-1/a.md"},
		{rule: "Read(.harness-{pictures,x}/**)", path: picture, fail: true},
		{rule: "Read([.]harness-pictures/**)", path: picture, fail: true},
		{rule: "Read(!src/**)", path: picture, fail: true},
		{rule: "Read(../repo/**)", path: picture, fail: true},
		{rule: "Read(~u/**)", path: picture, fail: true},
		{rule: "Read()", path: picture, fail: true},
		{rule: "Read(src/**", path: picture, fail: true},
		{rule: "Re*", path: picture, fail: true},
	}
	for _, tt := range tests {
		t.Run(tt.rule, func(t *testing.T) {
			got, err := s.matches(tt.rule, "Read", tt.path)
			if got != tt.want || (err != nil) != tt.fail {
				t.Errorf("matches(%s) = %t, %v; want %t, an error %t", tt.path, got, err, tt.want, tt.fail)
			}
		})
	}
}

// shippedAgents are the agents of harness/, by name.
func shippedAgents(t *testing.T) map[string]Agent {
	t.Helper()
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Agent{}
	for _, name := range cfg.Names() {
		if out[name], err = cfg.Agent(name); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// #665 AC-1, AC-2, AC-3, AC-5: whatever the engine's temporary directory, the rules of the shipped
// designer's command line let Read open a picture in PicturesDir, and refuse the engine's files of a
// call, the Claude configuration of home and /proc.
func TestTheDesignerCanReadItsPictures(t *testing.T) {
	// The checkout is not on disk: a test's own directory may lie under /tmp/ai-harness-*, which is refused.
	s := ruleScope{checkout: "/work/repo", home: "/home/u"}
	other := t.TempDir()
	target, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	designer := shippedAgents(t)["designer"]
	for name, tc := range map[string]struct {
		tmp  string
		dirs []string // where the engine's files of a call are, by every name they have
	}{
		"/tmp":                    {"/tmp", []string{"/tmp"}},
		"another directory":       {other, []string{other, "/tmp"}},
		"a link to a directory":   {link, []string{link, target, "/tmp"}},
		"inside the checkout":     {"/work/repo/.tmp", []string{"/tmp"}},
		"the checkout's pictures": {filepath.Join(s.checkout, PicturesDir), []string{"/tmp"}},
	} {
		t.Run(name, func(t *testing.T) {
			tmp, err := InputDir(tc.tmp, s.checkout)
			if err != nil {
				t.Fatal(err)
			}
			args := Args(Request{Agent: designer, Dir: s.checkout}, InputFiles{Prompt: "p", Tmp: tmp})
			allow, deny := flagValues(args, "--allowedTools"), flagValues(args, "--disallowedTools")
			for _, picture := range []string{"list-390.png", "list-1280.png"} {
				p := filepath.Join(s.checkout, PicturesDir, picture)
				if s.covered(t, deny, "Read", p) {
					t.Errorf("a deny rule refuses Read of %s: %v", p, deny)
				}
				if !s.covered(t, allow, "Read", p) {
					t.Errorf("no allow rule covers Read of %s: %v", p, allow)
				}
			}
			refused := []string{s.home + "/.claude/.credentials.json", s.home + "/.config/claude/settings.json"}
			for _, d := range tc.dirs {
				for _, f := range []string{"123", "hook-4/settings.json", "hook-4/" + SandboxPrefixConfig, "hook-4/tmp/list-390.png"} {
					refused = append(refused, filepath.Join(d, engineFilePrefix+f))
				}
			}
			for _, tool := range []string{"Read", "Grep", "Glob"} {
				for _, p := range refused {
					if !s.covered(t, deny, tool, p) {
						t.Errorf("%s of %s is not refused", tool, p)
					}
				}
			}
			for _, tool := range []string{"Read", "Grep"} {
				if !s.covered(t, deny, tool, "/proc/self/environ") {
					t.Errorf("%s of /proc is not refused", tool)
				}
			}
		})
	}
}

// #665 AC-4: a shipped agent's rules are its definition's and the engine's, and none names PicturesDir.
func TestShippedAgentsGetNoRuleForPictures(t *testing.T) {
	for name, a := range shippedAgents(t) {
		t.Run(name, func(t *testing.T) {
			args := Args(Request{Agent: a}, InputFiles{Prompt: "p", Tmp: "/tmp"})
			allow, deny := flagValues(args, "--allowedTools"), flagValues(args, "--disallowedTools")
			if !slices.Equal(allow, a.Allow) {
				t.Errorf("allow = %v, want the definition's %v", allow, a.Allow)
			}
			if want := append(slices.Clone(a.Deny), engineDenied...); !slices.Equal(deny, want) {
				t.Errorf("deny = %v, want %v", deny, want)
			}
			for _, r := range append(allow, deny...) {
				if strings.Contains(r, PicturesDir) {
					t.Errorf("rule %s names the pictures", r)
				}
			}
		})
	}
}

// #665 AC-11: a Bash command of the sandbox can write in PicturesDir.
func TestPicturesDirIsWritableInTheSandbox(t *testing.T) {
	for _, r := range sandbox.ReadOnlyInCheckout {
		if r.Name == PicturesDir || strings.HasPrefix(PicturesDir, r.Name+"/") {
			t.Errorf("%s is read-only in the sandbox", r.Name)
		}
	}
}

// #665 TD-2: the directory is a real one, mode 0700, whatever was in its place, and no link is followed.
func TestPicturesDir(t *testing.T) {
	const kept = "kept"
	for name, tc := range map[string]struct {
		before func(t *testing.T, path, outside string)
		holds  bool // the directory still holds its file after MakePicturesDir
	}{
		"missing": {before: func(*testing.T, string, string) {}},
		"a directory": {before: func(t *testing.T, path, _ string) {
			mustDo(t, os.Mkdir(path, 0o755))
			mustDo(t, os.WriteFile(filepath.Join(path, kept), nil, 0o600))
		}, holds: true},
		"a link":          {before: func(t *testing.T, path, outside string) { mustDo(t, os.Symlink(outside, path)) }},
		"a dangling link": {before: func(t *testing.T, path, outside string) { mustDo(t, os.Symlink(outside+"-no", path)) }},
		"a file":          {before: func(t *testing.T, path, _ string) { mustDo(t, os.WriteFile(path, nil, 0o600)) }},
	} {
		t.Run(name, func(t *testing.T) {
			checkout, outside := t.TempDir(), t.TempDir()
			mustDo(t, os.WriteFile(filepath.Join(outside, kept), nil, 0o600))
			path := filepath.Join(checkout, PicturesDir)
			tc.before(t, path, outside)
			mustDo(t, MakePicturesDir(checkout))
			info, err := os.Lstat(path)
			if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
				t.Fatalf("after MakePicturesDir: %v, %v; want a directory, mode 0700", info, err)
			}
			if _, err := os.Stat(filepath.Join(path, kept)); (err == nil) != tc.holds {
				t.Errorf("the file of the directory: %v, want it kept %t", err, tc.holds)
			}
			mustDo(t, RemovePicturesDir(checkout))
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Errorf("after RemovePicturesDir: %v, want it gone", err)
			}
			mustDo(t, RemovePicturesDir(checkout))
			if _, err := os.Stat(filepath.Join(outside, kept)); err != nil {
				t.Errorf("the link's target changed: %v", err)
			}
		})
	}
	t.Run("removing a link leaves its target", func(t *testing.T) {
		checkout, outside := t.TempDir(), t.TempDir()
		mustDo(t, os.WriteFile(filepath.Join(outside, kept), nil, 0o600))
		mustDo(t, os.Symlink(outside, filepath.Join(checkout, PicturesDir)))
		mustDo(t, RemovePicturesDir(checkout))
		if _, err := os.Stat(filepath.Join(outside, kept)); err != nil {
			t.Error(err)
		}
	})
	t.Run("no checkout", func(t *testing.T) {
		if err := MakePicturesDir(filepath.Join(t.TempDir(), "missing")); err == nil {
			t.Error("MakePicturesDir in a missing checkout succeeded")
		}
	})
}

func mustDo(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
