package advise

import (
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflowfile"
)

// The generated workflow files, without their extension.
const (
	agentsFile  = "agents"
	harnessFile = "harness"
	upgradeFile = "harness-upgrade"
)

// workflowSet is the workflow files that the platform uses.
type workflowSet struct {
	// files are the known files, sorted by path.
	files []workflowFile
	// doubts say why there may be other files: the platform is not known, or a directory was not listed.
	doubts []string
	// unlisted is the one of doubts that says why the generated files, at the top of the directory, are
	// not known; empty when they are.
	unlisted string
	// dir is the directory in use; empty when there is none or it is not known.
	dir string
}

// unlistedSet is the set of a directory whose files are not known.
func unlistedSet(doubt string) workflowSet {
	return workflowSet{doubts: []string{doubt}, unlisted: doubt}
}

// workflowFile is one workflow file: its path, its name under the workflow directory, and what was read.
type workflowFile struct {
	path, name string
	file
}

// is tells whether the file is one of the generated ones, at the top of the directory.
func (w workflowFile) is(generated ...string) bool {
	return slices.Contains(generated, strings.TrimSuffix(w.name, path.Ext(w.name)))
}

func (w workflowFile) generated() bool { return w.is(agentsFile, harnessFile, upgradeFile) }

// readWorkflows reads the files of the first workflow directory of the platform that exists.
func readWorkflows(fsys fs.FS, in Input) workflowSet {
	if in.Platform == "" {
		return unlistedSet("which workflow files are used depends on the platform: give --" + FlagPlatform)
	}
	rule := forge.WorkflowDirsOf(in.Platform)
	for _, dir := range rule.Paths {
		if declared(in.Unreadable, dir) {
			return unlistedSet(declaredDoubt(dir))
		}
		_, err := fs.Stat(fsys, dir)
		onDisk := !errors.Is(err, fs.ErrNotExist) || brokenLink(fsys, dir)
		if !onDisk && !slices.ContainsFunc(in.Unreadable, under(dir)) {
			continue
		}
		r := workflowReader{fsys: fsys, unreadable: in.Unreadable, dir: dir, subdirs: rule.Subdirs, set: workflowSet{dir: dir}}
		if onDisk {
			r.list(dir)
		}
		r.addDeclared()
		slices.SortFunc(r.set.files, func(a, b workflowFile) int { return strings.Compare(a.path, b.path) })
		return r.set
	}
	return workflowSet{}
}

// under returns the test for a path that lies under dir.
func under(dir string) func(string) bool {
	return func(p string) bool { return strings.HasPrefix(p, dir+"/") }
}

// workflowReader reads the files of one workflow directory into set.
type workflowReader struct {
	fsys       fs.FS
	unreadable []string
	dir        string
	subdirs    bool
	set        workflowSet
}

// list reads the workflow files of a directory and, where the platform does, of those under it. A
// symbolic link to a directory is not followed: the platform sees a file there.
func (r *workflowReader) list(dir string) {
	if declared(r.unreadable, dir) {
		r.set.doubts = append(r.set.doubts, declaredDoubt(dir))
		return
	}
	entries, err := fs.ReadDir(r.fsys, dir)
	if err != nil {
		doubt := readDoubt(dir, err)
		r.set.doubts = append(r.set.doubts, doubt)
		if dir == r.dir {
			r.set.unlisted = doubt
		}
		return
	}
	for _, e := range entries {
		p := path.Join(dir, e.Name())
		switch {
		case e.IsDir():
			if r.subdirs {
				r.list(p)
			}
		case forge.IsWorkflowFile(p):
			f := readFile(r.fsys, r.unreadable, p)
			if f.missing { // it was listed
				f = file{doubt: readDoubt(p, fs.ErrNotExist)}
			}
			r.add(p, f)
		}
	}
}

func (r *workflowReader) add(p string, f file) {
	r.set.files = append(r.set.files, workflowFile{path: p, name: strings.TrimPrefix(p, r.dir+"/"), file: f})
}

// addDeclared adds the declared paths that are not on the disk: a caller that could not read a file
// usually did not write it. One with the name of a workflow file is such a file, and another one a
// subdirectory that was not listed, which counts only where the platform reads subdirectories.
func (r *workflowReader) addDeclared() {
	for i, p := range r.unreadable {
		if !under(r.dir)(p) || slices.Contains(r.unreadable[:i], p) {
			continue
		}
		if !r.subdirs && path.Dir(p) != r.dir {
			continue
		}
		info, err := fs.Lstat(r.fsys, p)
		if err == nil && (info.IsDir() || info.Mode().IsRegular()) {
			continue // list has seen it
		}
		switch {
		case forge.IsWorkflowFile(p):
			if err != nil { // a link is on the disk, so list has seen it
				r.add(p, file{doubt: declaredDoubt(p)})
			}
		case r.subdirs:
			r.set.doubts = append(r.set.doubts, declaredDoubt(p))
		}
	}
}

// runMainImage tells whether the files are those of ai-harness itself: a job of a generated file runs the
// runner image that its main branch publishes, which no release writes.
func (w workflowSet) runMainImage() bool {
	for _, j := range w.jobs(agentsFile, harnessFile) {
		image, _, err := j.Container()
		if err != nil {
			continue
		}
		if tag, ok := workflowfile.RunnerTag(image); ok && (tag == "main" || tag == "main-go") {
			return true
		}
	}
	return false
}

// jobs are the jobs of the generated files that can be read.
func (w workflowSet) jobs(generated ...string) []workflowfile.Job {
	var out []workflowfile.Job
	for _, f := range w.files {
		if f.doubt != "" || !f.is(generated...) {
			continue
		}
		jobs, err := workflowfile.Jobs(string(f.content))
		if err != nil {
			continue // whoever needs the file names it; here another one may still tell
		}
		for _, j := range jobs {
			out = append(out, j)
		}
	}
	return out
}

// installed is the release that the generated jobs install, and false when it cannot be told: no job names
// one, they disagree, or the value is not a release.
func (w workflowSet) installed() (version.Parsed, bool) {
	values := w.releases()
	if len(values) != 1 {
		return version.Parsed{}, false
	}
	v, ok := version.Parse(values[0])
	return v, ok && v.Commit == ""
}

// releases are the values, each once and sorted, that the generated jobs give as the release they install.
func (w workflowSet) releases() []string {
	var out []string
	for _, j := range w.jobs(agentsFile, harnessFile, upgradeFile) {
		if v := j.Env(onboard.VersionEnv); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}
