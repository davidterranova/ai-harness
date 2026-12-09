package skill

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerate(t *testing.T) {
	tests := []struct {
		name    string
		prompt  string
		want    []string // substrings of the output, in order
		notWant []string
		wantErr string
	}{
		{
			name:    "the shared part, then the steps",
			prompt:  "<!-- shared:begin: note -->\nRules.\n\nTemplate.\n<!-- shared:end -->\n\nReport format.\n",
			want:    []string{"name: refine-ticket", "Do not edit.", "Rules.\n\nTemplate.\n\nSteps."},
			notWant: []string{"shared:begin", "shared:end", "note", "Report format."},
		},
		{name: "no markers", prompt: "Rules.", wantErr: "no shared part"},
		{name: "no end marker", prompt: "<!-- shared:begin -->\nRules.", wantErr: "no shared part"},
		{name: "markers swapped", prompt: "<!-- shared:end -->\n<!-- shared:begin -->\nRules.", wantErr: "no shared part"},
		{name: "begin marker not on its own line", prompt: "<!-- shared:begin --> Rules. <!-- shared:end -->", wantErr: "line of its own"},
		{name: "empty shared part", prompt: "<!-- shared:begin -->\n\n<!-- shared:end -->", wantErr: "empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := Generate([]byte(tt.prompt), []byte("\nSteps.\n\n"))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			s, pos := string(out), 0
			for _, w := range tt.want {
				i := strings.Index(s[pos:], w)
				if i < 0 {
					t.Fatalf("output misses %q (or has it out of order):\n%s", w, s)
				}
				pos += i + len(w)
			}
			for _, w := range tt.notWant {
				if strings.Contains(s, w) {
					t.Errorf("output holds %q:\n%s", w, s)
				}
			}
			if !strings.HasPrefix(s, "---\n") || !strings.HasSuffix(s, "Steps.\n") {
				t.Errorf("frontmatter first, one trailing newline:\n%q", s)
			}
		})
	}
}

// TestSkillIsUpToDate fails when skills/refine-ticket/SKILL.md is not what `make skill` generates
// from the refiner prompt and the steps: change those, never SKILL.md.
func TestSkillIsUpToDate(t *testing.T) {
	read := func(p string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "..", p))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	want, err := Generate(read(PromptPath), read(StepsPath))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(SkillPath), want) {
		t.Fatalf("%s is stale or edited by hand: run `make skill` and commit the result", SkillPath)
	}
}
