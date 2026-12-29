package upgrade

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
)

const (
	harnessFile = ".gitea/workflows/harness.yaml"
	featureForm = ".gitea/ISSUE_TEMPLATE/feature.md"
	bugForm     = ".gitea/ISSUE_TEMPLATE/bug.md"
)

// target is what the upgrade to a release renders for the project.yaml on the default branch.
func target(t *testing.T, f *fakeAdmin, tag string) map[string]string {
	t.Helper()
	proj, err := decodeProject(f.files[ProjectFile], catalog(t))
	if err != nil {
		t.Fatal(err)
	}
	files, err := onboard.Render(f, catalog(t), proj, onboard.Options{Bot: "ai-bot", Version: tag, SumsSHA256: testSums}, "main")
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestHandEdits(t *testing.T) {
	tests := []struct {
		name string
		edit func(t *testing.T, f *fakeAdmin)
		want []string
	}{
		{"nothing edited", func(*testing.T, *fakeAdmin) {}, nil},
		{"two files edited", func(_ *testing.T, f *fakeAdmin) {
			f.files[harnessFile] += "# mine\n"
			f.files[bugForm] += "mine\n"
		}, []string{bugForm, harnessFile}},
		{"a file deleted", func(_ *testing.T, f *fakeAdmin) { delete(f.files, bugForm) }, []string{bugForm}},
		{"the runners changed and are not rendered yet (EC-11)", func(_ *testing.T, f *fakeAdmin) {
			f.files[ProjectFile] += "\nrunners:\n  agent:\n    runs_on: big\n  sync:\n    runs_on: small\n"
		}, nil},
		{"a workflow version changed and is not rendered yet (EC-11)", func(_ *testing.T, f *fakeAdmin) {
			f.files[ProjectFile] = strings.Replace(customProject, "feature: 3", "feature: 4", 1)
		}, nil},
		{"the runners changed and a file was edited", func(_ *testing.T, f *fakeAdmin) {
			f.files[ProjectFile] += "\nrunners:\n  agent:\n    runs_on: big\n"
			f.files[agentsFile] += "# mine\n"
		}, []string{agentsFile}},
		{"a workflow enabled and not rendered yet (EC-11)", func(_ *testing.T, f *fakeAdmin) {
			unrecord(f, bugForm)
			delete(f.files, bugForm)
		}, nil},
		{"a file the record does not list", func(_ *testing.T, f *fakeAdmin) {
			unrecord(f, bugForm)
			f.files[bugForm] = "mine"
		}, []string{bugForm}},
		{"a file that already holds the target's content", func(t *testing.T, f *fakeAdmin) {
			f.files[harnessFile] = target(t, f, "v0.22.0")[harnessFile]
		}, nil},
		{"a file the upgrade does not write", func(_ *testing.T, f *fakeAdmin) {
			f.files[ProjectFile] = strings.Replace(customProject, "    bug: 1\n", "", 1)
			f.files[bugForm] += "mine\n"
		}, nil},
		{"the record itself", func(_ *testing.T, f *fakeAdmin) {
			f.files[onboard.RecordFile] = "<<<<<<< HEAD\n" + f.files[onboard.RecordFile]
		}, []string{onboard.RecordFile}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := onboarded(t, "v0.21.0")
			tt.edit(t, f)
			got, err := HandEdits(context.Background(), f, "main", target(t, f, "v0.22.0"))
			if err != nil || !slices.Equal(got, tt.want) {
				t.Errorf("HandEdits = %v, %v, want %v", got, err, tt.want)
			}
		})
	}
}

// unrecord removes the line of a path from the record.
func unrecord(f *fakeAdmin, path string) {
	var kept []string
	for _, l := range strings.SplitAfter(f.files[onboard.RecordFile], "\n") {
		if !strings.HasSuffix(l, "  "+path+"\n") {
			kept = append(kept, l)
		}
	}
	f.files[onboard.RecordFile] = strings.Join(kept, "")
}

func TestHandEditsWithoutARecord(t *testing.T) {
	f := onboarded(t, onboard.LastWithoutRecord)
	got, err := HandEdits(context.Background(), f, "main", target(t, f, "v0.21.0"))
	if !errors.Is(err, ErrNoRecord) || got != nil {
		t.Errorf("HandEdits = %v, %v, want ErrNoRecord", got, err)
	}
}

// unreadable fails to read one path.
type unreadable struct {
	forge.Files
	path string
}

func (u unreadable) FileContent(ctx context.Context, branch, path string) (string, string, error) {
	if path == u.path {
		return "", "", errors.New("502 bad gateway")
	}
	return u.Files.FileContent(ctx, branch, path)
}

func TestHandEditsReportsAFailedRead(t *testing.T) {
	f := onboarded(t, "v0.21.0")
	for _, path := range []string{onboard.RecordFile, featureForm} {
		_, err := HandEdits(context.Background(), unreadable{f, path}, "main", target(t, f, "v0.22.0"))
		if err == nil || errors.Is(err, ErrNoRecord) || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "502") {
			t.Errorf("%s: err = %v", path, err)
		}
	}
}

// The upgrade writes the record of what it renders, so once it is merged only a later edit counts,
// one made in the pull request included.
func TestUpgradeWritesTheRecord(t *testing.T) {
	ctx := context.Background()
	f := onboarded(t, onboard.LastWithoutRecord)
	if _, err := Run(ctx, f, catalog(t), opts("v0.21.0")); err != nil {
		t.Fatal(err)
	}
	written := f.commits["harness/upgrade-v0.21.0"]
	if written[onboard.RecordFile] != target(t, f, "v0.21.0")[onboard.RecordFile] {
		t.Errorf("the record is not the one of the rendered files:\n%s", written[onboard.RecordFile])
	}
	if !strings.Contains(f.Pulls[0].Body, "- `"+onboard.RecordFile+"`\n") {
		t.Errorf("the pull request does not list the record:\n%s", f.Pulls[0].Body)
	}
	maps.Copy(f.files, written) // merged
	if got, err := HandEdits(ctx, f, "main", target(t, f, "v0.22.0")); err != nil || len(got) != 0 {
		t.Errorf("after the merge: %v, %v", got, err)
	}
	f.files[harnessFile] += "# restored in the pull request\n"
	if got, err := HandEdits(ctx, f, "main", target(t, f, "v0.22.0")); err != nil || !slices.Equal(got, []string{harnessFile}) {
		t.Errorf("after an edit: %v, %v", got, err)
	}
}

func TestUpgradeToAReleaseWithoutTheRecord(t *testing.T) {
	f := onboarded(t, "v0.18.0")
	if _, err := Run(context.Background(), f, catalog(t), opts(onboard.LastWithoutRecord)); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.commits[BranchPrefix+onboard.LastWithoutRecord][onboard.RecordFile]; ok {
		t.Errorf("%s does not know the record", onboard.LastWithoutRecord)
	}
}
