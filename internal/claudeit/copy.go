package claudeit

import (
	"bytes"
	_ "embed"
	"fmt"
	"os/exec"
	"sync"
	"testing"
)

// repoRoot is this repository's root from the directory of a package under internal/, where go test
// runs that package's tests.
const repoRoot = "../.."

//go:embed clean-copy.sh
var cleanCopyScript string

// repoTar is the tar of this repository's tracked files, made once per test process, so every test of a
// package sees the same content.
var repoTar = sync.OnceValues(func() ([]byte, error) { return archive(repoRoot) })

// RepoCopy returns a new clean copy of this repository for one test: a git repository with one commit,
// which holds the tracked files with their working-tree content. The test and its agent may write in it.
func RepoCopy(t testing.TB) string {
	t.Helper()
	dir := extractRepo(t)
	if err := commit(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

// extractRepo is RepoCopy without the git repository.
func extractRepo(t testing.TB) string {
	t.Helper()
	tar, err := repoTar()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := extract(tar, dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

// archive is the tar of the tracked files of checkout, with their working-tree content.
func archive(checkout string) ([]byte, error) {
	cmd := exec.Command("sh", "-c", cleanCopyScript, "clean-copy.sh", "archive", checkout)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	tar, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("archive the tracked files of %s: %w\n%s", checkout, err, stderr.String())
	}
	return tar, nil
}

// extract unpacks tar in dir.
func extract(tar []byte, dir string) error {
	cmd := exec.Command("tar", "-xf", "-", "-C", dir)
	cmd.Stdin = bytes.NewReader(tar)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("extract the clean copy in %s: %w\n%s", dir, err, out)
	}
	return nil
}

// commit makes dir a git repository with one commit that holds every file.
func commit(dir string) error {
	cmd := exec.Command("sh", "-c", cleanCopyScript, "clean-copy.sh", "commit", dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("commit the clean copy in %s: %w\n%s", dir, err, out)
	}
	return nil
}
