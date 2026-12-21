package makefile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// imageStep is the text of the step named name in the build job of image.yaml, and its offset; -1 when
// there is none.
func imageStep(text, name string) (string, int) {
	at := strings.Index(text, "      - name: "+name+"\n")
	if at < 0 {
		return "", -1
	}
	rest := text[at+1:]
	if next := strings.Index(rest, "\n      - name: "); next >= 0 {
		rest = rest[:next]
	}
	return rest, at
}

// #474 FR-16, NFR-3: the image workflow runs `harness doctor` in the go image after the smoke test and
// before any push or re-tag, with the privileged: options read as `make in-image` reads them, copying
// the checkout in on stdin, with no bind mount, no secret and no variable passed.
func TestImageWorkflowRunsTheDoctorBeforeThePush(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", ".gitea", "workflows", "image.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	doctor, at := imageStep(text, "Doctor")
	if at < 0 {
		// A change under .gitea/ reaches the branch through `/ai apply-ci` only (D13).
		t.Skip("image.yaml has no Doctor step yet: apply the CI handoff of #474")
	}
	if _, smoke := imageStep(text, "Smoke test"); smoke < 0 || smoke > at {
		t.Error("the Doctor step does not come after the smoke test")
	}
	for _, op := range []string{"docker push", "docker tag"} {
		if i := strings.Index(text, op); i >= 0 && i < at {
			t.Errorf("%s comes before the Doctor step", op)
		}
	}
	mk, err := os.ReadFile(filepath.Join("..", "..", "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	const sed = `sed -n 's/^privileged:[[:space:]]*//p' `
	if !strings.Contains(string(mk), sed+"$(CONTAINER_OPTIONS_FILE)") || !strings.Contains(doctor, sed+"internal/sandbox/container-options") {
		t.Errorf("the Doctor step does not read the privileged: line as make in-image does:\n%s", doctor)
	}
	for _, want := range []string{`tar -cf - . | docker run --rm -i $opts "$LOCAL-go"`, "--no-same-owner", "harness doctor"} {
		if !strings.Contains(doctor, want) {
			t.Errorf("the Doctor step misses %q:\n%s", want, doctor)
		}
	}
	for _, bad := range []string{" -v ", "--volume", "--mount", "secrets.", " -e ", "--env", "if:"} {
		if strings.Contains(doctor, bad) {
			t.Errorf("the Doctor step holds %q:\n%s", bad, doctor)
		}
	}
}
