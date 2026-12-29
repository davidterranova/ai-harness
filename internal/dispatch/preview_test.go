package dispatch

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

func TestPreview(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret.png")
	if err := os.WriteFile(secret, append(slices.Clone(pngMagic), "secret"...), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		render func(out string) error
		ok     bool
	}{
		"rendered":           {func(out string) error { return os.WriteFile(out, pngMagic, 0o644) }, true},
		"nothing written":    {func(string) error { return nil }, false},
		"not a picture":      {func(out string) error { return os.WriteFile(out, []byte("token=abc"), 0o644) }, false},
		"a link to a secret": {func(out string) error { return os.Symlink(secret, out) }, false},
		"a swapped directory": {func(out string) error {
			dir := filepath.Dir(out)
			if err := os.RemoveAll(dir); err != nil {
				return err
			}
			if err := os.Symlink(filepath.Dir(secret), dir); err != nil {
				return err
			}
			return os.Rename(secret, filepath.Join(filepath.Dir(secret), filepath.Base(out)))
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			dir, mocks := t.TempDir(), &fakeMocks{}
			states := &StateRunner{Project: project.Config{MocksRender: "render"}}
			states.Checks = func(_ context.Context, at, command string) (string, error) {
				args := strings.Fields(command)
				return "", tc.render(filepath.Join(at, args[2]))
			}
			r := &stateRun{s: &Service{T: forge.NewMemory(nil), Dir: dir, Mocks: mocks, States: states, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}, is: forge.Issue{Number: 5}}
			got, err := r.preview(context.Background(), "list", "https://mocks.example/k/list.html", "<!DOCTYPE html>")
			if (err == nil) != tc.ok || tc.ok != strings.Contains(got, `alt="list on a phone"`) || !tc.ok && len(mocks.files) != 0 {
				t.Errorf("preview = %q, %v; published %v", got, err, mocks.files)
			}
			if left, _ := filepath.Glob(filepath.Join(dir, ".harness-mocks-*")); len(left) != 0 {
				t.Errorf("left behind: %v", left)
			}
		})
	}
}
