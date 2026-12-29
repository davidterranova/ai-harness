package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	pngcodec "image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/mockstore"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// pngOf is a PNG picture of w × h pixels.
func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := pngcodec.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestThumbnailSize(t *testing.T) {
	for name, tc := range map[string]struct {
		data []byte
		want string
		ok   bool
	}{
		"a phone screen":    {pngOf(t, 390, 844), `width="185" height="400"`, true},
		"a short picture":   {pngOf(t, 390, 300), `width="200" height="154"`, true},
		"a very tall one":   {pngOf(t, 390, 3000), `width="52" height="400"`, true},
		"a small one":       {pngOf(t, 150, 100), `width="150" height="100"`, true},
		"a thread":          {pngOf(t, 1, 3000), `width="1" height="400"`, true},
		"unread dimensions": {pngMagic, `height="400"`, false},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := thumbnailSize(tc.data)
			if got != tc.want || (err == nil) != tc.ok {
				t.Errorf("thumbnailSize = %q, %v; want %q, ok %t", got, err, tc.want, tc.ok)
			}
		})
	}
}

// thumbnailCell is the cell of the mock-up name with a phone picture of the display size size.
func thumbnailCell(name, size string) string {
	const at = "https://mocks.example/k/"
	return fmt.Sprintf(`<td align="center" valign="top"><a href="%[1]s%[2]s-390.png" target="_blank"><img src="%[1]s%[2]s-390.png" alt="%[2]s on a phone" %[3]s></a>`+
		`<br><a href="%[1]s%[2]s.html" target="_blank">%[2]s</a> · <a href="%[1]s%[2]s-1280.png" target="_blank">desktop</a></td>`, at, name, size)
}

// designWith runs a designer round whose report holds the mock-ups names, in a repository that renders
// each with picture, or renders nothing when picture is nil. It returns the report and the forge.
func designWith(t *testing.T, mocks Mocks, picture func(name string) ([]byte, error), names ...string) (string, *forge.Memory) {
	t.Helper()
	rep := designerReply("first")
	for _, n := range names {
		rep.Text += "\n\nMOCKUP: " + n + ".html\n<!DOCTYPE html>\n<p>secretpage</p>\n"
	}
	runner := &roleRunner{replies: map[string][]agent.Result{"refiner": {uxReportOf("required — a screen")}, "designer": {rep}}}
	mem, svc := uxSetup(t, runner, project.AutonomyStandard)
	svc.Mocks = mocks
	renderWith(svc, picture)
	runUX(t, mem, svc)
	return lastComment(mem, 5), mem
}

// renderWith makes the repository render its mock-ups: the pictures of a page are picture(its name).
func renderWith(svc *Service, picture func(name string) ([]byte, error)) {
	if picture == nil {
		return
	}
	svc.States.Project.MocksRender = "render"
	svc.States.Checks = func(_ context.Context, at, command string) (string, error) {
		args := strings.Fields(command)
		data, err := picture(strings.TrimSuffix(filepath.Base(args[1]), ".html"))
		if err != nil {
			return "", err
		}
		return "", os.WriteFile(filepath.Join(at, args[2]), data, 0o644)
	}
}

// runUX refines #5, approves it and runs the designer.
func runUX(t *testing.T, mem *forge.Memory, svc *Service) {
	t.Helper()
	ctx := context.Background()
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refine: RunState = %t, %v", ran, err)
	}
	command(t, mem, svc, "/ai approve")
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("design: RunState = %t, %v", ran, err)
	}
}

func TestMockupsInTheDesignersReport(t *testing.T) {
	phone := pngOf(t, 390, 844)
	const size = `width="185" height="400"`
	render := func(string) ([]byte, error) { return phone, nil }

	t.Run("thumbnails in rows of 4, folded whole", func(t *testing.T) {
		names := []string{"e", "a", "d", "b", "c"}
		got, _ := designWith(t, &fakeMocks{}, render, names...)
		table := "<table>\n<tr>\n"
		for i, n := range names {
			if i == thumbnailsInRow {
				table += "</tr>\n<tr>\n"
			}
			table += thumbnailCell(n, size) + "\n"
		}
		table += "</tr>\n</table>"
		_, full, folded := strings.Cut(got, fullBegin)
		full, _, _ = strings.Cut(full, fullEnd)
		if !folded || !strings.Contains(full, mockupsHead+"\n\n"+table) {
			t.Errorf("the report lacks, inside \"Full report\":\n%s\n\ngot:\n%s", table, got)
		}
		for _, n := range names {
			if c := strings.Count(got, "/k/"+n+".html"); c != 1 {
				t.Errorf("%s.html is linked %d times", n, c)
			}
		}
		if strings.Contains(got, "![") || strings.Contains(got, "secretpage") {
			t.Errorf("report:\n%s", got)
		}
	})

	t.Run("no renderer: links only", func(t *testing.T) {
		got, _ := designWith(t, &fakeMocks{}, nil, "list", "tiles")
		want := mockupsHead + "\n\n" + `- <a href="https://mocks.example/k/list.html" target="_blank">list</a>` + "\n" +
			`- <a href="https://mocks.example/k/tiles.html" target="_blank">tiles</a>`
		if !strings.Contains(got, want) || strings.Contains(got, "<img") || strings.Contains(got, "<table>") {
			t.Errorf("report:\n%s", got)
		}
	})

	t.Run("one is not rendered", func(t *testing.T) {
		got, _ := designWith(t, &fakeMocks{}, func(name string) ([]byte, error) {
			if name == "tiles" {
				return nil, errors.New("no browser")
			}
			return phone, nil
		}, "list", "tiles")
		for _, want := range []string{
			`- <a href="https://mocks.example/k/tiles.html" target="_blank">tiles</a>` + "\n\n<table>\n<tr>\n" + thumbnailCell("list", size) + "\n</tr>\n</table>",
			"⚠️ No preview (see the run log): `tiles.html`.",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("report lacks %q:\n%s", want, got)
			}
		}
		if strings.Count(got, "<img") != 1 || strings.Count(got, "/k/list.html") != 1 {
			t.Errorf("report:\n%s", got)
		}
	})

	t.Run("unread dimensions", func(t *testing.T) {
		got, _ := designWith(t, &fakeMocks{}, func(string) ([]byte, error) { return pngMagic, nil }, "list")
		if !strings.Contains(got, thumbnailCell("list", `height="400"`)) || strings.Contains(got, "width=") || strings.Contains(got, "⚠️ No preview") {
			t.Errorf("report:\n%s", got)
		}
	})
}

func TestMockupsOfARenderedQuestion(t *testing.T) {
	const ask = "NEEDS_INPUT:\n1. Which layout?\n\n- (a) Tiles. Mock-up: `tiles.html`.\n\nRecommendation: (a).\n\nMOCKUP: tiles.html\n<!DOCTYPE html>\n<p>secretpage</p>\n"
	runner := &roleRunner{replies: map[string][]agent.Result{"refiner": {uxReportOf("required — a screen")}, "designer": {reply(ask, 0.5)}}}
	mem, svc := uxSetup(t, runner, project.AutonomyStandard)
	svc.Mocks = &fakeMocks{}
	phone := pngOf(t, 390, 844)
	renderWith(svc, func(string) ([]byte, error) { return phone, nil })
	runUX(t, mem, svc)
	got := lastComment(mem, 5)
	named := `Mock-up: <a href="https://mocks.example/k/tiles.html" target="_blank">tiles</a>.`
	cell := thumbnailCell("tiles", `width="185" height="400"`)
	if at := strings.Index(got, named); at < 0 || strings.Index(got, cell) < at || strings.Contains(got, "secretpage") || strings.Contains(got, "- <a") {
		t.Errorf("question:\n%s", got)
	}
}

// The description keeps Markdown links, which the removal at closing reads.
func TestMockupLinksOfTheDescriptionAreRemovedAtClosing(t *testing.T) {
	ctx := context.Background()
	const repo, at = "o/r", "https://mocks.example/"
	names := []string{"list", "tiles"}
	mocks := &fakeMocks{base: at + mockstore.TicketPrefix(repo, 5)}
	phone := pngOf(t, 390, 844)
	_, mem := designWith(t, mocks, func(string) ([]byte, error) { return phone, nil }, names...)
	for _, n := range names {
		if want := fmt.Sprintf("- [%s](%s%s.html)", n, mocks.base, n); !strings.Contains(body(t, mem, 5), want) {
			t.Fatalf("the description lacks %q:\n%s", want, body(t, mem, 5))
		}
	}

	objects := slices.Clone(mocks.files)
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = io.WriteString(w, "<ListBucketResult>")
		for _, f := range objects {
			_, _ = io.WriteString(w, "<Contents><Key>"+mockstore.TicketPrefix(repo, 5)+f+"</Key></Contents>")
		}
		_, _ = io.WriteString(w, "</ListBucketResult>")
	}))
	defer store.Close()
	mem.SetOpen(5, false)
	cleaner := mockstore.Cleaner{
		Store:   mockstore.New(mockstore.Config{Endpoint: store.URL, Bucket: "b", Region: "us-east-1", PublicURL: strings.TrimSuffix(at, "/"), AccessKey: "key", SecretKey: "secret"}),
		Tickets: mem, Repo: repo, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if err := cleaner.Ticket(ctx, 5); err != nil {
		t.Fatal(err)
	}
	got := body(t, mem, 5)
	for _, n := range names {
		if want := fmt.Sprintf("- %s (%s)", n, mockstore.Removed); !strings.Contains(got, want) {
			t.Errorf("the description lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, at) {
		t.Errorf("a link is left:\n%s", got)
	}
}
