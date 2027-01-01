package memwatch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The files of a cgroup: 1,690 MiB in use without the cache, of the 1,849 the cluster reports.
const (
	current = "1938817024\n" // 1,849 MiB
	stat    = "anon 1700000000\nactive_file 104857600\ninactive_file 41943040\nslab_reclaimable 19922944\nworkingset_refault_anon 7\nworkingset_refault_file 11000000\n"
	meminfo = "MemTotal:        2048000 kB\nMemFree:          100000 kB\nMemAvailable:     512000 kB\n"
	vmstat  = "nr_free_pages 25000\nworkingset_refault_file 42\noom_kill 3\n"
)

// cgroupFiles are the files of the cgroup dir with a memory.max of limit.
func cgroupFiles(dir, limit string) map[string]string {
	base := filepath.Join("sys/fs/cgroup", dir)
	return map[string]string{
		filepath.Join(base, "memory.max"): limit + "\n", filepath.Join(base, "memory.current"): current,
		filepath.Join(base, "memory.stat"): stat, filepath.Join(base, "memory.events"): "low 0\noom 2\noom_kill 1\n",
	}
}

func TestFiles(t *testing.T) {
	proc := map[string]string{"proc/meminfo": meminfo, "proc/vmstat": vmstat}
	own := func(path string) map[string]string { return map[string]string{"proc/self/cgroup": "0::" + path + "\n"} }
	const gib2 = "2147483648"
	tests := []struct {
		name  string
		files []map[string]string
		place Place // "" for a sample that fails
		scope Scope
		used  int64 // in MiB
		limit int64
		pages int64 // -1 for no count
		kills int64
	}{
		{"its own limit, without memory.pressure (AC-11)", []map[string]string{proc, own("/job"), cgroupFiles("job", gib2)}, "/job", ScopeJob, 1690, 2048, 11000000, 1},
		{"no limit anywhere (AC-12)", []map[string]string{proc, own("/a/b"), cgroupFiles("a/b", "max"), cgroupFiles("a", "max")}, procPlace, ScopeMachine, 1500, 2000, 42, 3},
		{"no cgroup files", []map[string]string{proc, own("/")}, procPlace, ScopeMachine, 1500, 2000, 42, 3},
		{"cgroup v1 only (A-12)", []map[string]string{proc, {"proc/self/cgroup": "4:memory:/job\n"}, cgroupFiles("job", gib2)}, procPlace, ScopeMachine, 1500, 2000, 42, 3},
		{"the limit on a parent (AC-24)", []map[string]string{proc, own("/svc/job"), cgroupFiles("svc/job", "max"), cgroupFiles("svc", gib2)}, "/svc", ScopeJob, 1690, 2048, 11000000, 1},
		{"the lowest limit on the parent", []map[string]string{own("/svc/job"), cgroupFiles("svc/job", "4294967296"), cgroupFiles("svc", gib2)}, "/svc", ScopeJob, 1690, 2048, 11000000, 1},
		{"a tie goes to the closest", []map[string]string{own("/svc/job"), cgroupFiles("svc/job", gib2), cgroupFiles("svc", gib2)}, "/svc/job", ScopeJob, 1690, 2048, 11000000, 1},
		{"a path outside the visible root", []map[string]string{proc, own("/../../other"), cgroupFiles("", gib2), cgroupFiles("other", "1")}, "/", ScopeJob, 1690, 2048, 11000000, 1},
		{"a path the container does not see", []map[string]string{proc, own("/system.slice/docker-1.scope"), cgroupFiles("", gib2)}, "/", ScopeJob, 1690, 2048, 11000000, 1},
		{"no count of re-read pages (EC-3)", []map[string]string{{"proc/meminfo": meminfo}}, procPlace, ScopeMachine, 1500, 2000, -1, -1},
		{"nothing to read (AC-10)", nil, "", "", 0, 0, 0, 0},
		{"a cgroup with a limit it cannot read never falls back to /proc", []map[string]string{proc, own("/job"), cgroupFiles("job", "garbage")}, "", "", 0, 0, 0, 0},
		{"a cgroup with a limit and no statistics never falls back to /proc", []map[string]string{proc, own("/job"), {"sys/fs/cgroup/job/memory.max": gib2, "sys/fs/cgroup/job/memory.current": current}}, "", "", 0, 0, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			for _, files := range tt.files {
				for name, text := range files {
					name = filepath.Join(root, name)
					if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
			src := Files{Root: root}
			s, err := src.Sample("")
			if tt.place == "" {
				if err == nil {
					t.Errorf("sample %+v, want an error", s)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			count := func(n *uint64) int64 {
				if n == nil {
					return -1
				}
				return int64(*n)
			}
			if s.Place != tt.place || s.Scope != tt.scope || s.Used != tt.used*mib || s.Limit != tt.limit*mib || count(s.Refaults) != tt.pages || count(s.OOMKills) != tt.kills || s.At.IsZero() {
				t.Errorf("sample %+v, %d MiB of %d, %d pages, %d kills; want %+v", s, s.Used/mib, s.Limit/mib, count(s.Refaults), count(s.OOMKills), tt)
			}
			if again, err := src.Sample(s.Place); err != nil || again.Used != s.Used || again.Limit != s.Limit || again.Place != s.Place {
				t.Errorf("the next sample at %q = %+v, %v; want the same place and values", s.Place, again, err)
			}
		})
	}
}

// The use never goes below 0, whatever the cache counts.
func TestTheUseOfACgroupIsNeverNegative(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "sys/fs/cgroup/job")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"memory.max": "1000", "memory.current": "10", "memory.stat": strings.Replace(stat, "anon 1700000000", "anon 0", 1)} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if s, err := (Files{Root: root}).Sample("/job"); err != nil || s.Used != 0 || s.OOMKills != nil {
		t.Errorf("sample %+v, %v; want a use of 0 and no kills", s, err)
	}
}
