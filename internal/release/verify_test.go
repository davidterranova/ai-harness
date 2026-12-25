package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// verifyKeys are the fake curl's keys of a file of v1.2.3, on the release page and in the package.
func verifyKeys(name string) (page, pkg string) {
	return "GEThttp:__forge_o_r_releases_download_v1.2.3_" + name, "GET_pkg_ai-bot_generic_harness_v1.2.3_" + name
}

// archiveOf is a release archive whose bin/harness prints says.
func archiveOf(t *testing.T, name, says string) string {
	t.Helper()
	script := "#!/bin/sh\necho '" + says + "'\n"
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	w := tar.NewWriter(gz)
	if err := w.WriteHeader(&tar.Header{Name: name + "/bin/harness", Mode: 0o755, Size: int64(len(script))}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(script)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func releaseJSON(t *testing.T, draft bool, names []string) string {
	t.Helper()
	assets := []map[string]string{}
	for _, n := range names {
		assets = append(assets, map[string]string{"name": n})
	}
	b, err := json.Marshal(map[string]any{"draft": draft, "assets": assets})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestVerify publishes a complete fake release, breaks it in one way per case, and checks that
// verify.sh names the problem and fails; the complete one passes.
func TestVerify(t *testing.T) {
	needTools(t, "jq", "tar")
	const (
		tag      = "v1.2.3"
		sumsName = "harness_v1.2.3_checksums.txt"
		tagKey   = "GET_tags_v1.2.3"
		relKey   = "GET_releases_tags_v1.2.3"
		index    = `{"manifests":[{"platform":{"os":"linux","architecture":"amd64"}},{"platform":{"os":"linux","architecture":"arm64"}},{"platform":{"os":"unknown","architecture":"unknown"}}]}`
	)
	host := "harness_v1.2.3_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
	other := "harness_v1.2.3_linux_amd64.tar.gz"
	if host == other {
		other = "harness_v1.2.3_darwin_arm64.tar.gz"
	}
	cases := []struct {
		name  string
		says  string // what the archives' binary prints, the tag when empty
		sums  func(sums string) string
		brk   func(t *testing.T, fake string, names []string)
		wants []string // the problems named; none when the release is complete
	}{
		{name: "complete"},
		{name: "the tag is on another commit", brk: func(t *testing.T, fake string, _ []string) {
			answer(t, fake, tagKey, 200, `{"commit":{"sha":"abc123"}}`)
		}, wants: []string{"the tag v1.2.3 is on abc123"}},
		{name: "no tag", brk: func(t *testing.T, fake string, _ []string) {
			answer(t, fake, tagKey, 404, `{}`)
		}, wants: []string{"read the tag v1.2.3: HTTP 404"}},
		{name: "no release", brk: func(t *testing.T, fake string, _ []string) {
			answer(t, fake, relKey, 404, `{}`)
		}, wants: []string{"read the release v1.2.3: HTTP 404"}},
		{name: "a draft", brk: func(t *testing.T, fake string, names []string) {
			answer(t, fake, relKey, 200, releaseJSON(t, true, names))
		}, wants: []string{"is a draft"}},
		{name: "a file missing from the release", brk: func(t *testing.T, fake string, names []string) {
			answer(t, fake, relKey, 200, releaseJSON(t, false, names[:len(names)-1])) // install.sh, the last by name
			page, _ := verifyKeys("install.sh")
			answer(t, fake, page, 404, "")
		}, wants: []string{"the release v1.2.3 holds [", "download install.sh from the release: HTTP 404", "2 problem(s)"}},
		{name: "a file twice", brk: func(t *testing.T, fake string, names []string) {
			answer(t, fake, relKey, 200, releaseJSON(t, false, append([]string{names[0]}, names...)))
		}, wants: []string{"the release v1.2.3 holds ["}},
		{name: "a file missing from the package", brk: func(t *testing.T, fake string, _ []string) {
			_, pkg := verifyKeys(other)
			answer(t, fake, pkg, 404, "")
		}, wants: []string{"download " + other + " from the package: HTTP 404"}},
		{name: "the package holds other bytes", brk: func(t *testing.T, fake string, _ []string) {
			_, pkg := verifyKeys(other)
			answer(t, fake, pkg, 200, "other")
		}, wants: []string{other + " differs between the release and the package"}},
		{name: "a wrong checksum", brk: func(t *testing.T, fake string, _ []string) {
			page, pkg := verifyKeys(other)
			answer(t, fake, page, 200, "cut short")
			answer(t, fake, pkg, 200, "cut short")
		}, wants: []string{other + " does not match its checksum"}},
		{name: "no checksum line", sums: func(s string) string { return strings.Replace(s, "  install.sh\n", "  x\n", 1) },
			wants: []string{sumsName + " has no line for install.sh"}},
		{name: "no checksum file", brk: func(t *testing.T, fake string, _ []string) {
			page, _ := verifyKeys(sumsName)
			answer(t, fake, page, 404, "")
		}, wants: []string{"download " + sumsName + " from the release: HTTP 404", "has no line for install.sh"}},
		{name: "the binary is another version", says: "v1.2.2", wants: []string{`says "v1.2.2", want v1.2.3`}},
		{name: "no image", brk: func(t *testing.T, fake string, _ []string) {
			if err := os.Remove(filepath.Join(fake, "image_v1.2.3")); err != nil {
				t.Fatal(err)
			}
		}, wants: []string{"the image forge/ai-bot/harness-runner:v1.2.3 cannot be read"}},
		{name: "an architecture missing from the go image", brk: func(t *testing.T, fake string, _ []string) {
			write(t, filepath.Join(fake, "image_v1.2.3-go"), strings.Replace(index, "arm64", "riscv64", 1))
		}, wants: []string{"the image forge/ai-bot/harness-runner:v1.2.3-go lacks arm64"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			says := c.says
			if says == "" {
				says = tag
			}
			files := map[string]string{"install.sh": "#!/bin/sh\n"}
			for _, target := range defaultTargets {
				name := "harness_v1.2.3_" + strings.Replace(target, "/", "_", 1)
				files[name+".tar.gz"] = archiveOf(t, name, says)
			}
			names := make([]string, 0, len(files)+1)
			sums := ""
			for name, content := range files {
				names = append(names, name)
				sums += fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(content)), name)
			}
			if c.sums != nil {
				sums = c.sums(sums)
			}
			files[sumsName] = sums
			names = append(names, sumsName)
			sort.Strings(names)

			dir := newRepo(t, tag, "")
			fake := fakeCurl(t)
			for name, content := range files {
				page, pkg := verifyKeys(name)
				answer(t, fake, page, 200, content)
				answer(t, fake, pkg, 200, content)
			}
			answer(t, fake, tagKey, 200, `{"commit":{"sha":"`+gitIn(t, dir, "rev-parse", "HEAD")+`"}}`)
			answer(t, fake, relKey, 200, releaseJSON(t, false, names))
			// docker buildx imagetools inspect --raw IMAGE:TAG answers <fake>/image_TAG.
			write(t, filepath.Join(fake, "bin", "docker"), "#!/bin/sh\nfor a; do ref=$a; done\ncat \"$FAKE/image_${ref##*:}\"\n")
			if err := os.Chmod(filepath.Join(fake, "bin", "docker"), 0o755); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(fake, "image_v1.2.3"), index)
			write(t, filepath.Join(fake, "image_v1.2.3-go"), index)
			if c.brk != nil {
				c.brk(t, fake, names)
			}

			out, err := run(t, dir, fake, "verify.sh", tag)
			if (err != nil) != (len(c.wants) > 0) || (err == nil && !strings.Contains(out, "v1.2.3 is complete")) {
				t.Fatalf("verify.sh: %v, want problems %q:\n%s", err, c.wants, out)
			}
			for _, want := range c.wants {
				if !strings.Contains(out, want) {
					t.Errorf("the log misses %q:\n%s", want, out)
				}
			}
			if got := calls(t, fake); strings.Contains(got, "-K") || strings.Contains(got, "-X POST") || strings.Contains(got, "-X DELETE") {
				t.Errorf("verify.sh sent a token or changed something:\n%s", got)
			}
		})
	}
}
