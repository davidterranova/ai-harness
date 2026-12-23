package optin

import (
	"strings"
	"testing"
)

func TestCheckPattern(t *testing.T) {
	tests := map[string]string{ // pattern → part of the error, "" for none
		"harness/claude.yaml":  "",
		"internal/sandbox/**":  "",
		"**/x.go":              "",
		"a/*/b/[ab]?.go":       "",
		"":                     "empty pattern",
		"/harness/claude.yaml": "no leading /",
		"harness//claude.yaml": "empty segment",
		"harness/":             "empty segment",
		"./harness":            `segment "."`,
		"harness/../x":         `segment ".."`,
		"[":                    `invalid pattern "["`,
		"a/[b":                 `invalid pattern "a/[b"`,
	}
	for pattern, want := range tests {
		err := CheckPattern(pattern)
		if want == "" {
			if err != nil {
				t.Errorf("CheckPattern(%q) = %v", pattern, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("CheckPattern(%q) = %v, want %q", pattern, err, want)
		}
	}
}

// FR-2: each refusal names the key and the entry.
func TestValidateAll(t *testing.T) {
	ok := Suite{Name: "claude-it", Command: "make test-claude-it", Paths: []string{"harness/**"}}
	with := func(f func(*Suite)) Suite {
		s := ok
		s.Paths = append([]string(nil), ok.Paths...)
		f(&s)
		return s
	}
	other := Suite{Name: "sandbox-it", Command: "make test-sandbox-it", Paths: []string{"internal/sandbox/**"}}
	tests := map[string]struct {
		suites []Suite
		want   []string // parts of the error; none for no error
	}{
		"none":           {nil, nil},
		"valid":          {[]Suite{ok, other}, nil},
		"no name":        {[]Suite{other, with(func(s *Suite) { s.Name = "" })}, []string{"opt_in_tests[1]: no name"}},
		"no command":     {[]Suite{other, other, with(func(s *Suite) { s.Command = " " })}, []string{"opt_in_tests[2] (claude-it): no command"}},
		"no paths":       {[]Suite{with(func(s *Suite) { s.Paths = nil })}, []string{"opt_in_tests[0] (claude-it): no paths"}},
		"two names":      {[]Suite{ok, other, other, ok}, []string{`opt_in_tests[2]: name "sandbox-it" is used twice`, `opt_in_tests[3]: name "claude-it" is used twice`}},
		"bad name":       {[]Suite{with(func(s *Suite) { s.Name = "Claude IT" })}, []string{`opt_in_tests[0]: name "Claude IT" must match`}},
		"dash first":     {[]Suite{with(func(s *Suite) { s.Name = "-x" })}, []string{`opt_in_tests[0]: name "-x" must match`}},
		"name too long":  {[]Suite{with(func(s *Suite) { s.Name = strings.Repeat("a", 41) })}, []string{`opt_in_tests[0]: name "` + strings.Repeat("a", 41)}},
		"two lines":      {[]Suite{with(func(s *Suite) { s.Command = "make a\nmake b" })}, []string{"opt_in_tests[0] (claude-it): the command must be one line"}},
		"a backtick":     {[]Suite{with(func(s *Suite) { s.Command = "make `x`" })}, []string{"opt_in_tests[0] (claude-it): the command must not hold a backtick"}},
		"bad pattern":    {[]Suite{with(func(s *Suite) { s.Paths = []string{"a/**", "["} })}, []string{`opt_in_tests[0] (claude-it).paths[1]: invalid pattern "["`}},
		"several faults": {[]Suite{{Name: "x"}}, []string{"opt_in_tests[0] (x): no command", "opt_in_tests[0] (x): no paths"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			err := ValidateAll(tc.suites)
			if len(tc.want) == 0 {
				if err != nil {
					t.Fatalf("ValidateAll = %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("ValidateAll = nil, want %q", tc.want)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("ValidateAll = %v, want %q", err, w)
				}
			}
		})
	}
}

func TestSuiteValidate(t *testing.T) {
	if err := (Suite{Name: "a", Command: "make a", Paths: []string{"a/**"}}).Validate(); err != nil {
		t.Errorf("Validate = %v", err)
	}
	err := Suite{Name: "a", Paths: []string{"ok", "[", ""}}.Validate()
	for _, w := range []string{"no command", `paths[1]: invalid pattern "["`, "paths[2]: empty pattern"} {
		if err == nil || !strings.Contains(err.Error(), w) {
			t.Errorf("Validate = %v, want %q", err, w)
		}
	}
}
