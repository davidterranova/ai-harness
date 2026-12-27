package dispatch

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

var attachmentPath = regexp.MustCompile("`([^`]+/attachment-[^`]+)`")

var png = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 20)...)

// readingRunner reads, during the call, the attachments the task names, as the agent would.
type readingRunner struct {
	req   agent.Request
	files map[string][]byte // by file name
}

func (r *readingRunner) Run(_ context.Context, req agent.Request) (agent.Result, error) {
	r.req, r.files = req, map[string][]byte{}
	for _, m := range attachmentPath.FindAllStringSubmatch(req.Task, -1) {
		data, err := os.ReadFile(m[1])
		if err != nil {
			return agent.Result{}, err
		}
		if filepath.Dir(m[1]) != req.Texts {
			return agent.Result{}, fmt.Errorf("%s is not in the readable directory %q", m[1], req.Texts)
		}
		r.files[filepath.Base(m[1])] = data
	}
	return agent.Result{Text: "answer"}, nil
}

func TestAgentGetsTheAttachmentsOfItsTask(t *testing.T) {
	const base = forge.MemoryAttachments
	runner := &readingRunner{}
	mem, svc := setup(t, runner)
	svc.Dir, svc.TempDir = t.TempDir(), t.TempDir()
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)
	mem.Attached = map[string][]byte{
		base + "a": svg, base + "b": png, base + "c.md": []byte("# Zones\n"), base + "d": []byte("PK\x03\x04zip"),
		base + "e": bytes.Repeat([]byte("x"), maxAttachmentBytes+1),
	}
	body := `<img alt="P01_aloe" src="` + base + `a"> ![../../plan](` + base + `b) [notes](` + base + `c.md) [z](` + base + `d) [big](` + base + `e) [lost](` + base + `f) ![web](https://example.com/x.png)`
	if err := mem.EditIssueBody(context.Background(), 7, body); err != nil {
		t.Fatal(err)
	}
	mem.AddComment(7, "dev", "again ![again]("+base+"a)")
	mem.AddComment(7, "dev", "/ai ask what is on the plan?")
	if _, err := svc.HandleIssue(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	want := map[string][]byte{"attachment-01-p01-aloe.svg": svg, "attachment-02-plan.png": png, "attachment-03-notes.md": []byte("# Zones\n")}
	if len(runner.files) != len(want) {
		t.Errorf("files = %d, want %d; task:\n%s", len(runner.files), len(want), runner.req.Task)
	}
	for name, data := range want {
		if !bytes.Equal(runner.files[name], data) {
			t.Errorf("%s = %q, want %q", name, runner.files[name], data)
		}
	}
	for _, line := range []string{
		"- z (" + base + "d): **not available**, not an image, a PDF or a text file.",
		"- big (" + base + "e): **not available**, larger than 10 MB.",
		"- lost (" + base + "f): **not available**, the platform does not give this file to the harness.",
		"Do not guess what a file that is not available holds.",
	} {
		if !strings.Contains(runner.req.Task, line) {
			t.Errorf("the task misses %q", line)
		}
	}
	if left := entriesOf(t, svc.TempDir); len(left) != 0 {
		t.Errorf("files left after the run: %v", left)
	}
}

func TestTaskWithoutAttachmentsIsUnchanged(t *testing.T) {
	runner := &readingRunner{}
	mem, svc := setup(t, runner)
	svc.Dir, svc.TempDir = t.TempDir(), t.TempDir()
	mem.AddComment(7, "dev", "/ai ask see https://example.com/x.png")
	if _, err := svc.HandleIssue(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(runner.req.Task, "## Attachments") || runner.req.Texts != "" {
		t.Errorf("texts = %q, task:\n%s", runner.req.Texts, runner.req.Task)
	}
}

func TestAttachmentLimitsAndOneDownloadPerRun(t *testing.T) {
	svc := textService(t, &stepRunner{})
	mem := svc.T.(*forge.Memory)
	mem.Attached = map[string][]byte{}
	var text strings.Builder
	for i := range maxAttachments + 1 {
		u := fmt.Sprintf("%sn%d", forge.MemoryAttachments, i)
		mem.Attached[u] = []byte("text")
		text.WriteString(u + "\n")
	}
	ctx, done := svc.openTexts(context.Background())
	defer done()
	first := svc.withAttachments(ctx, 7, fixedTask("x", text.String())).String()
	if got := len(attachmentPath.FindAllString(first, -1)); got != maxAttachments {
		t.Errorf("downloaded %d, want %d", got, maxAttachments)
	}
	if !strings.Contains(first, "over the limit of 40 attachments per run") {
		t.Error("the task does not name the limit")
	}
	mem.Attached = nil // a second download would find nothing
	if again := svc.withAttachments(ctx, 7, fixedTask("x", text.String())).String(); again != first {
		t.Error("the second call of the run lists other files")
	}
}

func TestAttachmentKind(t *testing.T) {
	for _, tc := range []struct{ name, data, kind, ext string }{
		{"shot.txt", string(png), "image/png", ".png"},
		{"photo.png", "plain text", "text/plain", ".txt"},
		{"a.YAML", "a: 1", "text/plain", ".yaml"},
		{"a.b/c", "a", "text/plain", ".txt"},
		{"x.pdf", "%PDF-1.7", "application/pdf", ".pdf"},
		{"x.mp4", "\x00\x00\x00\x18ftypmp42", "", ""},
		{"x.txt", "caf\xe9", "", ""},
	} {
		if kind, ext := attachmentKind(forge.Attachment{Name: tc.name, URL: "https://f/x"}, []byte(tc.data)); kind != tc.kind || ext != tc.ext {
			t.Errorf("%s = %q %q, want %q %q", tc.name, kind, ext, tc.kind, tc.ext)
		}
	}
}
