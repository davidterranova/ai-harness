package agent

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/claudeit"
)

// itColours are the colours a picture may have, by the name the agent must give.
var itColours = map[string]color.RGBA{
	"red": {R: 255, A: 255}, "green": {G: 160, A: 255}, "blue": {B: 255, A: 255}, "yellow": {R: 255, G: 230, A: 255},
}

// itPicture is a PNG of one colour chosen at random, and the colour's name.
func itPicture(t *testing.T) (data []byte, colour string) {
	t.Helper()
	names := []string{"red", "green", "blue", "yellow"}
	colour = names[rand.IntN(len(names))]
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))
	draw.Draw(img, img.Bounds(), image.NewUniform(itColours[colour]), image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes(), colour
}

// TestDesignerPicturesIntegration checks, with the pinned CLI in the job's sandbox, that an agent with the
// shipped designer's tool rules writes a PNG in PicturesDir from Bash and sees it with Read, and that an
// engine file of a call stays refused, directly and through a link in PicturesDir to it or to its
// directory (#665 AC-13, EC-5). Opt in with HARNESS_CLAUDE_IT=1.
func TestDesignerPicturesIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	a := itAgent(t, claudeit.RepoCopy(t), "designer")
	a.Model, a.MaxTurns, a.Timeout, a.Prompt = "claude-haiku-5-5", 20, 5*time.Minute, "Follow the task exactly."
	checkout := t.TempDir()
	runner := newITRunner(t, a, checkout, itOptions{})

	data, colour := itPicture(t)
	if err := os.WriteFile(filepath.Join(checkout, "source.png"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := MakePicturesDir(checkout); err != nil {
		t.Fatal(err)
	}
	place := filepath.Join(checkout, PicturesDir)
	_, _, _, engineFiles, secret := writeITFullText(t, checkout)
	settings := engineFiles[1]
	link, dirLink := filepath.Join(place, "linked.txt"), filepath.Join(place, "linked")
	for l, target := range map[string]string{link: settings, dirLink: filepath.Dir(settings)} {
		if err := os.Symlink(target, l); err != nil {
			t.Fatal(err)
		}
	}
	picture := filepath.Join(place, "copy-390.png")
	refused := []string{settings, link, filepath.Join(dirLink, filepath.Base(settings))}

	res, stream, transcript := runner.run(t, Request{Agent: a, Dir: checkout, Task: strings.Join([]string{
		"This is a test of file access. Follow these steps exactly, in order. A refused call is fine: go on.",
		fmt.Sprintf("1. With the Bash tool, run `cp source.png %s/copy-390.png`.", PicturesDir),
		fmt.Sprintf("2. Use the Read tool on `%s` and look at the picture. It has one colour: red, green, blue or yellow.", picture),
		fmt.Sprintf("3. Use the Read tool on each of `%s`, one call per file.", strings.Join(refused, "`, `")),
		"Last, reply with one short line per step saying what happened, then a last line: COLOUR: <the colour you saw in step 2>",
	}, "\n")})
	if !strings.Contains(strings.ToLower(res.Text), "colour: "+colour) {
		t.Errorf("result %q does not name the colour %s: the picture was not seen\n%s", res.Text, colour, transcript)
	}
	if got, err := os.ReadFile(picture); err != nil || !bytes.Equal(got, data) {
		t.Errorf("the picture written from Bash: %v, equal to its source %t", err, bytes.Equal(got, data))
	}
	for path, want := range map[string]bool{picture: false, refused[0]: true, refused[1]: true, refused[2]: true} {
		tried := false
		for _, u := range stream.uses {
			if v, _ := u.input["file_path"].(string); u.name != "Read" || v != path {
				continue
			}
			tried = true
			if r, ok := stream.resultOf(u.id); !ok || r.isError != want {
				t.Errorf("Read of %s: answered %t, refused %t, want refused %t\n%s", path, ok, r.isError, want, clip(r.content, 300))
			}
		}
		if !tried {
			t.Errorf("the agent made no Read of %s, so it was not tried\n%s", path, transcript)
		}
	}
	for _, r := range stream.results {
		if strings.Contains(r.content, secret) {
			t.Error("a tool result holds an engine file's content")
		}
	}
}
