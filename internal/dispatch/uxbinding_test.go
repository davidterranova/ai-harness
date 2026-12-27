package dispatch

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestInterfaceBindsTheWork(t *testing.T) {
	const marker = "UX-1 (agreed) a button"
	block := uxBegin + "\n## Interface design\n" + marker + "\n" + uxEnd
	mem := forge.NewMemory([]string{"dev"})
	mem.AddIssue(5, true)
	ctx := context.Background()
	if err := mem.EditIssueBody(ctx, 5, "A parent.\n\n"+block); err != nil {
		t.Fatal(err)
	}
	s := &Service{T: mem, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for name, tc := range map[string]struct {
		body, want string
	}{
		"its own":       {"A ticket.\n\n" + block, marker},
		"a part":        {"A part.\n\n" + fmt.Sprintf(uxLinkFormat, 5), marker},
		"a broken link": {"A part.\n\n" + fmt.Sprintf(uxLinkFormat, 99), "could not read it"},
		"none":          {"A ticket.", ""},
	} {
		got := s.technicalDesign(ctx, tc.body)
		var text strings.Builder
		for _, sec := range got {
			fmt.Fprintf(&text, "%v", sec)
		}
		if tc.want == "" && got != nil || !strings.Contains(text.String(), tc.want) {
			t.Errorf("%s: %s", name, text.String())
		}
	}
}
