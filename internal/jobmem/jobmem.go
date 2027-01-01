// Package jobmem reads the memory of the agents job from cgroup v2: its limit, and whether it is exhausted
// (#815). A leaf: it imports no other package of the engine.
package jobmem

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The thresholds of Exhausted (TD-10 of #808).
const (
	// The file pages need a tenth of the limit, and no more than maxFileRoom.
	fileRoomShare = 10
	maxFileRoom   = 256 << 20
	// minRefaultRate is the rate, in bytes per second, at which evicted pages are read again.
	minRefaultRate = 16 << 20
)

// Memory is the memory of the job the engine runs in.
type Memory struct {
	// Limit is the job's memory limit, in bytes: every process of the job shares it.
	Limit int64
	// dir is the directory of the cgroup that has the limit.
	dir string
}

// Find finds the memory limit that applies to this process: the smallest memory.max of its cgroup and of
// those above it that the job can see. root is where the files of the system are, "/" but in a test. It
// returns nil with no error when the process has no limit, and an error when that cannot be known, as on a
// machine without cgroup v2.
func Find(root string) (*Memory, error) {
	group, err := ownGroup(filepath.Join(root, "proc/self/cgroup"))
	if err != nil {
		return nil, err
	}
	top, mount, err := groupMount(filepath.Join(root, "proc/self/mountinfo"))
	if err != nil {
		return nil, err
	}
	// The mount may show the hierarchy from a cgroup below its top: the job's own, in a container.
	rel, err := filepath.Rel(top, group)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return nil, fmt.Errorf("the cgroup %s of this process is not under the mounted one, %s", group, top)
	}
	var (
		m     *Memory
		found bool
	)
	for ; ; rel = path.Dir(rel) {
		dir := filepath.Join(root, mount, rel)
		limit, err := readLimit(filepath.Join(dir, "memory.max"))
		switch {
		case errors.Is(err, fs.ErrNotExist): // the top of the hierarchy has none
		case err != nil:
			return nil, err
		default:
			found = true
			// On a tie, the cgroup above: it holds the processes of the one below too.
			if limit > 0 && (m == nil || limit <= m.Limit) {
				m = &Memory{Limit: limit, dir: dir}
			}
		}
		if rel == "." {
			break
		}
	}
	if !found {
		return nil, errors.New("no cgroup of this process has a memory.max")
	}
	return m, nil
}

// ownGroup is the cgroup v2 path of the process, from its cgroup file: the line "0::<path>".
func ownGroup(file string) (string, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("read the cgroup of this process: %w", err)
	}
	for line := range strings.Lines(string(b)) {
		if p, ok := strings.CutPrefix(strings.TrimSpace(line), "0::"); ok {
			return p, nil
		}
	}
	return "", errors.New("this process is in no cgroup v2")
}

// groupMount is the mount of the cgroup v2 hierarchy, from a mountinfo file: the cgroup it shows at its
// top, and where it is.
func groupMount(file string) (top, mount string, err error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return "", "", fmt.Errorf("find the cgroup v2 mount: %w", err)
	}
	for line := range strings.Lines(string(b)) {
		// id parent major:minor root mount-point options [optional fields] - type source options
		mnt, fsys, ok := strings.Cut(line, " - ")
		f := strings.Fields(mnt)
		if ok && len(f) >= 5 && strings.HasPrefix(fsys, "cgroup2 ") {
			return f[3], f[4], nil
		}
	}
	return "", "", errors.New("no cgroup v2 hierarchy is mounted")
}

// readLimit is the limit of a memory.max file, 0 for "max".
func readLimit(file string) (int64, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return 0, fmt.Errorf("read the memory limit: %w", err)
	}
	s := strings.TrimSpace(string(b))
	if s == "max" {
		return 0, nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("read the memory limit: %s holds %q", file, s)
	}
	return n, nil
}

// Reading is the state of the job's memory at one time, in bytes.
type Reading struct {
	// Used is the memory in use, the page cache included.
	Used int64
	// Held is what the kernel cannot reclaim: anonymous and shared memory, and its own.
	Held int64
	// Refaulted is how much was evicted and read again, since the cgroup was made.
	Refaulted int64
}

// heldStats are the entries of memory.stat that Held adds up.
var heldStats = map[string]bool{
	"anon": true, "shmem": true,
	"slab_unreclaimable": true, "kernel_stack": true, "pagetables": true, "sec_pagetables": true,
	"percpu": true, "vmalloc": true, "sock": true,
}

// Read reads the state of the job's memory now.
func (m *Memory) Read() (Reading, error) {
	current, err := os.ReadFile(filepath.Join(m.dir, "memory.current"))
	if err != nil {
		return Reading{}, fmt.Errorf("read the memory in use: %w", err)
	}
	var r Reading
	if r.Used, err = strconv.ParseInt(strings.TrimSpace(string(current)), 10, 64); err != nil {
		return Reading{}, fmt.Errorf("read the memory in use: %w", err)
	}
	stat, err := os.ReadFile(filepath.Join(m.dir, "memory.stat"))
	if err != nil {
		return Reading{}, fmt.Errorf("read what holds the memory: %w", err)
	}
	for line := range strings.Lines(string(stat)) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		refault := strings.HasPrefix(name, "workingset_refault_")
		if !refault && !heldStats[name] {
			continue
		}
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return Reading{}, fmt.Errorf("read what holds the memory: %s: %w", name, err)
		}
		if refault {
			r.Refaulted += n * int64(os.Getpagesize()) // counted in pages
		} else {
			r.Held += n
		}
	}
	return r, nil
}

// Exhausted reports whether the job's memory is exhausted at the reading now, elapsed after the reading
// before (TD-10 of #808): what the kernel cannot reclaim leaves too little room for file pages, and pages
// it evicts are read again at a high rate, so they were in use. A page cache that fills the memory up to
// the limit is not enough: the kernel can reclaim it.
func (m *Memory) Exhausted(before, now Reading, elapsed time.Duration) bool {
	if elapsed <= 0 || m.Limit-now.Held >= min(m.Limit/fileRoomShare, maxFileRoom) {
		return false
	}
	return float64(now.Refaulted-before.Refaulted) >= minRefaultRate*elapsed.Seconds()
}

// MiB writes a size in bytes in whole MiB, as "1850 MiB".
func MiB(bytes int64) string { return fmt.Sprintf("%d MiB", bytes>>20) }
