package jobmem

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const mib = 1 << 20

// writeRoot writes files, by path, in a new root.
func writeRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func mountinfo(top string) string {
	return "20 1 0:19 / /proc rw,nosuid - proc proc rw\n" +
		"30 20 0:26 " + top + " /sys/fs/cgroup ro,nosuid,relatime shared:4 - cgroup2 cgroup rw\n"
}

// #815 TD-12, EC-1: the smallest limit that applies, none, or an error that says why it is not known.
func TestFind(t *testing.T) {
	const (
		cgroup = "proc/self/cgroup"
		mounts = "proc/self/mountinfo"
		sys    = "sys/fs/cgroup/"
	)
	for name, tc := range map[string]struct {
		files   map[string]string
		want    int64
		dir     string
		wantErr bool
	}{
		"a container with its own cgroup namespace": {files: map[string]string{cgroup: "0::/\n", mounts: mountinfo("/"), sys + "memory.max": "1939865600\n"}, want: 1850 * mib, dir: sys},
		"a container with the host's namespace":     {files: map[string]string{cgroup: "0::/docker/abc\n", mounts: mountinfo("/docker/abc"), sys + "memory.max": "1939865600\n"}, want: 1850 * mib, dir: sys},
		"the smallest is above": {files: map[string]string{cgroup: "0::/job/init\n", mounts: mountinfo("/"),
			sys + "job/memory.max": "1048576\n", sys + "job/init/memory.max": "2097152\n"}, want: mib, dir: sys + "job"},
		"the smallest is below": {files: map[string]string{cgroup: "0::/job/init\n", mounts: mountinfo("/"),
			sys + "job/memory.max": "2097152\n", sys + "job/init/memory.max": "1048576\n"}, want: mib, dir: sys + "job/init"},
		"one without a limit below": {files: map[string]string{cgroup: "0::/job/init\n", mounts: mountinfo("/"),
			sys + "job/memory.max": "1048576\n", sys + "job/init/memory.max": "max\n"}, want: mib, dir: sys + "job"},
		"the same limit twice": {files: map[string]string{cgroup: "0::/job/init\n", mounts: mountinfo("/"),
			sys + "job/memory.max": "1048576\n", sys + "job/init/memory.max": "1048576\n"}, want: mib, dir: sys + "job"},
		"no limit":                 {files: map[string]string{cgroup: "0::/\n", mounts: mountinfo("/"), sys + "memory.max": "max\n"}},
		"no memory.max":            {files: map[string]string{cgroup: "0::/\n", mounts: mountinfo("/")}, wantErr: true},
		"a value of another form":  {files: map[string]string{cgroup: "0::/\n", mounts: mountinfo("/"), sys + "memory.max": "lots\n"}, wantErr: true},
		"cgroup v1":                {files: map[string]string{cgroup: "5:memory:/docker/abc\n", mounts: mountinfo("/")}, wantErr: true},
		"no cgroup v2 mount":       {files: map[string]string{cgroup: "0::/\n", mounts: "20 1 0:19 / /proc rw - proc proc rw\n"}, wantErr: true},
		"a cgroup out of the view": {files: map[string]string{cgroup: "0::/other\n", mounts: mountinfo("/docker/abc"), sys + "memory.max": "1048576\n"}, wantErr: true},
		"no /proc":                 {wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			root := writeRoot(t, tc.files)
			m, err := Find(root)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want an error: %t", err, tc.wantErr)
			}
			if tc.want == 0 {
				if m != nil {
					t.Errorf("memory = %+v, want none", m)
				}
				return
			}
			if m == nil || m.Limit != tc.want || m.dir != filepath.Join(root, tc.dir) {
				t.Errorf("memory = %+v, want the limit %d of %s", m, tc.want, tc.dir)
			}
		})
	}
}

// #815 TD-10: what counts as held and as read again, and what does not.
func TestRead(t *testing.T) {
	stat := "anon 100\nfile 9000\nkernel 7000\nkernel_stack 10\npagetables 20\nsec_pagetables 1\npercpu 2\nsock 3\nvmalloc 4\nshmem 50\n" +
		"file_mapped 8000\nslab_reclaimable 6000\nslab_unreclaimable 30\nworkingset_refault_anon 2\nworkingset_refault_file 5\nworkingset_activate_file 900\n"
	m := &Memory{dir: writeRoot(t, map[string]string{"memory.current": "12345\n", "memory.stat": stat})}
	got, err := m.Read()
	if want := (Reading{Used: 12345, Held: 220, Refaulted: 7 * int64(os.Getpagesize())}); err != nil || got != want {
		t.Errorf("Read = %+v, %v; want %+v", got, err, want)
	}
	for name, files := range map[string]map[string]string{
		"no memory.current":  {"memory.stat": stat},
		"no memory.stat":     {"memory.current": "1\n"},
		"a bad use":          {"memory.current": "x\n", "memory.stat": stat},
		"a bad memory.stat ": {"memory.current": "1\n", "memory.stat": "anon x\n"},
	} {
		if r, err := (&Memory{dir: writeRoot(t, files)}).Read(); err == nil {
			t.Errorf("%s: Read = %+v, want an error", name, r)
		}
	}
}

// #815 FR-1, NFR-1, TD-10: both halves are needed, each at its threshold.
func TestExhausted(t *testing.T) {
	const every = 5 * time.Second
	for _, tc := range []struct {
		name                 string
		limit, held, refault int64 // MiB; refault is per second
		elapsed              time.Duration
		want                 bool
	}{
		{"the incident", 1850, 1750, 2355, every, true},
		{"a page cache in use, with room", 1850, 600, 2355, every, false},
		{"held memory with no refault", 1850, 1750, 0, every, false},
		{"room for a tenth of the limit", 1000, 900, 100, every, false},
		{"just less than a tenth", 1000, 901, 100, every, true},
		{"room for 256 MiB of a large limit", 8192, 8192 - 256, 100, every, false},
		{"just less than 256 MiB", 8192, 8192 - 255, 100, every, true},
		{"16 MiB/s", 1850, 1750, 16, every, true},
		{"15 MiB/s", 1850, 1750, 15, every, false},
		{"a late sample", 1850, 1750, 16, time.Minute, true},
		{"no time between the two", 1850, 1750, 2355, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := Reading{Refaulted: 1000 * mib}
			now := Reading{Held: tc.held * mib, Refaulted: before.Refaulted + tc.refault*mib*int64(tc.elapsed/time.Second)}
			if got := (&Memory{Limit: tc.limit * mib}).Exhausted(before, now, tc.elapsed); got != tc.want {
				t.Errorf("Exhausted = %t, want %t", got, tc.want)
			}
		})
	}
}

func ExampleMiB() {
	fmt.Println(MiB(1939865600))
	// Output: 1850 MiB
}
