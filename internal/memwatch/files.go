package memwatch

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Files reads the memory from the files of Linux under the root directory Root ("/" on a real machine):
// those of the cgroup (v2) with the lowest memory limit among the process's own and its parents, else
// /proc. Where they are missing, as on macOS, every sample fails.
type Files struct{ Root string }

const (
	cgroupRoot = "sys/fs/cgroup"
	// procPlace is the Place of the machine's values; any other is the path of a cgroup.
	procPlace Place = "proc"

	refaultKey = "workingset_refault_file"
	oomKey     = "oom_kill"
)

// Sample implements Source.
func (f Files) Sample(place Place) (Sample, error) {
	if place == "" {
		var err error
		if place, err = f.find(); err != nil {
			return Sample{}, err
		}
	}
	var (
		s   Sample
		err error
	)
	if place == procPlace {
		s, err = f.machine()
	} else {
		s, err = f.cgroup(string(place))
	}
	if err != nil {
		return Sample{}, err
	}
	s.Place, s.At = place, time.Now()
	return s, nil
}

// find is the cgroup with the lowest limit, the closest to the process on a tie, else procPlace.
func (f Files) find() (Place, error) {
	dir, ok, err := f.ownCgroup()
	if err != nil {
		return "", err
	}
	if !ok {
		return procPlace, nil
	}
	found, lowest := procPlace, int64(math.MaxInt64)
	for {
		limit, ok, err := f.limit(dir)
		if err != nil {
			return "", err
		}
		if ok && limit < lowest {
			found, lowest = Place(dir), limit
		}
		if dir == "/" {
			return found, nil
		}
		dir = path.Dir(dir)
	}
}

// ownCgroup is the path of the process's cgroup (v2) below the cgroup root, "/" for one outside the root
// that the process can see; false without one.
func (f Files) ownCgroup() (string, bool, error) {
	text, err := f.read("proc/self/cgroup")
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	for _, line := range strings.Split(text, "\n") {
		p, ok := strings.CutPrefix(line, "0::")
		if !ok {
			continue
		}
		if p == "/.." || strings.HasPrefix(p, "/../") {
			return "/", true, nil
		}
		return path.Clean("/" + p), true, nil
	}
	return "", false, nil
}

// limit is the memory limit of a cgroup; false without one: "max", or no file.
func (f Files) limit(dir string) (int64, bool, error) {
	text, err := f.read(path.Join(cgroupRoot, dir, "memory.max"))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	text = strings.TrimSpace(text)
	if text == "max" {
		return 0, false, nil
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, false, fmt.Errorf("read memory.max of %s: %w", dir, err)
	}
	return n, true, nil
}

// cgroup is the sample of a cgroup with a limit.
func (f Files) cgroup(dir string) (Sample, error) {
	limit, ok, err := f.limit(dir)
	if err != nil {
		return Sample{}, err
	}
	if !ok {
		return Sample{}, fmt.Errorf("the cgroup %s has no memory limit any more", dir)
	}
	text, err := f.read(path.Join(cgroupRoot, dir, "memory.current"))
	if err != nil {
		return Sample{}, err
	}
	current, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	if err != nil {
		return Sample{}, fmt.Errorf("read memory.current of %s: %w", dir, err)
	}
	stat, err := f.counters(path.Join(cgroupRoot, dir, "memory.stat"))
	if err != nil {
		return Sample{}, err
	}
	used := current
	for _, k := range []string{"active_file", "inactive_file", "slab_reclaimable"} {
		v, ok := stat[k]
		if !ok {
			return Sample{}, fmt.Errorf("memory.stat of %s has no %s", dir, k)
		}
		used -= int64(v)
	}
	s := Sample{Scope: ScopeJob, Used: max(used, 0), Limit: limit, Refaults: counter(stat, refaultKey)}
	// The kills are for the log only: a sample stands without them.
	if events, err := f.counters(path.Join(cgroupRoot, dir, "memory.events")); err == nil {
		s.OOMKills = counter(events, oomKey)
	}
	return s, nil
}

// machine is the sample of the whole machine.
func (f Files) machine() (Sample, error) {
	info, err := f.counters("proc/meminfo")
	if err != nil {
		return Sample{}, err
	}
	total, ok := info["MemTotal:"]
	available, ok2 := info["MemAvailable:"]
	if !ok || !ok2 {
		return Sample{}, errors.New("/proc/meminfo has no MemTotal or no MemAvailable")
	}
	const kib = 1024
	s := Sample{Scope: ScopeMachine, Used: (int64(total) - int64(available)) * kib, Limit: int64(total) * kib}
	// Without the counts, the use and the limit still stand (EC-3).
	if stat, err := f.counters("proc/vmstat"); err == nil {
		s.Refaults, s.OOMKills = counter(stat, refaultKey), counter(stat, oomKey)
	}
	return s, nil
}

// counters reads a file of "<name> <number>" lines; what follows the number (a unit) is ignored, and so is
// a line of another form.
func (f Files) counters(name string) (map[string]uint64, error) {
	text, err := f.read(name)
	if err != nil {
		return nil, err
	}
	out := map[string]uint64{}
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if n, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
			out[fields[0]] = n
		}
	}
	return out, nil
}

// counter is the count named key, nil when the file has none.
func counter(counts map[string]uint64, key string) *uint64 {
	if n, ok := counts[key]; ok {
		return &n
	}
	return nil
}

func (f Files) read(name string) (string, error) {
	b, err := os.ReadFile(filepath.Join(f.Root, filepath.FromSlash(name)))
	return string(b), err
}
