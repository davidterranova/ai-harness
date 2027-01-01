package agent

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/jobmem"
)

// memSim simulates a job limited to 1,850 MiB, its processes and the clock of a call's watch.
type memSim struct {
	t       *testing.T
	root    string
	watch   *memoryWatch
	logs    bytes.Buffer
	now     time.Time
	refault int64 // MiB read again so far
}

func newMemSim(t *testing.T) *memSim {
	t.Helper()
	s := &memSim{t: t, root: t.TempDir(), now: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	s.write("proc/self/cgroup", "0::/\n")
	s.write("proc/self/mountinfo", "30 20 0:26 / /sys/fs/cgroup ro - cgroup2 cgroup rw\n")
	s.write("sys/fs/cgroup/memory.max", strconv.Itoa(1850<<20))
	job, err := jobmem.Find(s.root)
	if err != nil {
		t.Fatal(err)
	}
	s.watch = newMemoryWatch(&MemoryWatch{Job: job}, t.TempDir(), slog.New(slog.NewTextHandler(&s.logs, nil)))
	old := procDir
	procDir = filepath.Join(s.root, "proc")
	t.Cleanup(func() { procDir = old })
	return s
}

func (s *memSim) write(name, content string) {
	s.t.Helper()
	p := filepath.Join(s.root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// process adds a process that holds anon and shmem MiB.
func (s *memSim) process(pid, ppid, anon, shmem int) {
	s.write(fmt.Sprintf("proc/%d/stat", pid), fmt.Sprintf("%d (a (b) c) S %d %d 0", pid, ppid, pid))
	s.write(fmt.Sprintf("proc/%d/status", pid), fmt.Sprintf("Name:\tx\nVmRSS:\t%d kB\nRssAnon:\t%d kB\nRssFile:\t99999999 kB\nRssShmem:\t%d kB\n", (anon+shmem)<<10, anon<<10, shmem<<10))
}

// command registers a command whose prefix is pid, with one process below it, through bwrap's two, that holds
// mib MiB.
func (s *memSim) command(pid, mib int) *RunningCommand {
	s.t.Helper()
	s.process(pid, 1, 9, 0)
	s.process(pid+1, pid, 1, 0)
	s.process(pid+2, pid+1, mib-1, 0)
	r, err := RegisterCommand(s.watch.dir, pid)
	if err != nil {
		s.t.Fatal(err)
	}
	return r
}

// pass lets d pass, with anon MiB held by processes, cache MiB of page cache, and refault MiB/s read again.
func (s *memSim) pass(d time.Duration, anon, cache, refault int64) {
	for end := s.now.Add(d); s.now.Before(end); {
		s.now = s.now.Add(DefaultMemorySample)
		s.refault += refault * int64(DefaultMemorySample/time.Second)
		s.write("sys/fs/cgroup/memory.current", strconv.FormatInt((anon+cache)<<20, 10))
		s.write("sys/fs/cgroup/memory.stat", fmt.Sprintf("anon %d\nfile %d\nworkingset_refault_anon 0\nworkingset_refault_file %d\n",
			anon<<20, cache<<20, s.refault<<20/int64(os.Getpagesize())))
		s.watch.sample(s.now)
	}
}

// exhaust lets d pass with the incident's figures: no kernel kill, three processes of about 570 MiB and
// 2.3 GiB/s read again.
func (s *memSim) exhaust(d time.Duration) { s.pass(d, 1750, 95, 2355) }

// healthy lets d pass with room in the memory.
func (s *memSim) healthy(d time.Duration) { s.pass(d, 400, 300, 0) }

func asked(t *testing.T, r *RunningCommand) *MemoryStopRequest {
	t.Helper()
	req, err := r.StopRequest()
	if err != nil {
		t.Fatal(err)
	}
	return req
}

// #815 AC-1, FR-1, FR-2: the incident's figures have the command stopped once they have lasted 60 seconds,
// not before, and the request gives the limit and the memory in use.
func TestMemoryWatchStopsAfterAMinute(t *testing.T) {
	s := newMemSim(t)
	c := s.command(100, 1710)
	s.healthy(10 * time.Second)
	s.exhaust(time.Minute) // the first reading that shows it starts the count
	if r := asked(t, c); r != nil {
		t.Fatalf("asked to stop before the 60 seconds: %+v", r)
	}
	s.exhaust(DefaultMemorySample)
	if r := asked(t, c); r == nil || *r != (MemoryStopRequest{Limit: 1850 << 20, Used: 1845 << 20}) {
		t.Errorf("request = %+v, want one with the limit and the memory in use", r)
	}
	if s.logs.Len() != 0 {
		t.Errorf("log = %s, want none: the stop is logged from its record", s.logs.String())
	}
}

// #815 AC-3, AC-4, NFR-1, EC-2: what does not stop a command.
func TestMemoryWatchLeavesACommandAlone(t *testing.T) {
	for name, run := range map[string]func(*memSim){
		"AC-3: 5 minutes of a full page cache that is read again": func(s *memSim) { s.pass(5*time.Minute, 500, 1345, 2355) },
		"much held memory, and nothing read again":                func(s *memSim) { s.pass(5*time.Minute, 1750, 95, 0) },
		"AC-4: 40 seconds, then a recovery":                       func(s *memSim) { s.exhaust(40 * time.Second); s.healthy(5 * time.Minute) },
		"exhausted again and again, with a reading between": func(s *memSim) {
			for range 5 {
				s.exhaust(55 * time.Second)
				s.healthy(DefaultMemorySample)
			}
		},
		"a reading that fails": func(s *memSim) {
			s.exhaust(55 * time.Second)
			if err := os.Remove(filepath.Join(s.root, "sys/fs/cgroup/memory.stat")); err != nil {
				s.t.Fatal(err)
			}
			for range 2 {
				s.now = s.now.Add(DefaultMemorySample)
				s.watch.sample(s.now)
			}
			if n := strings.Count(s.logs.String(), "cannot be read"); n != 1 {
				s.t.Errorf("log = %s, want the failure once", s.logs.String())
			}
			s.exhaust(time.Minute)
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newMemSim(t)
			c := s.command(100, 1000)
			s.healthy(10 * time.Second)
			run(s)
			if r := asked(t, c); r != nil {
				t.Errorf("asked to stop: %+v", r)
			}
		})
	}
}

// #815 AC-5, EC-3: the command that holds the most is stopped; 60 seconds later, the next one, whether or
// not the first has ended. A prefix that is gone is passed over.
func TestMemoryWatchStopsTheLargestCommand(t *testing.T) {
	s := newMemSim(t)
	small, large := s.command(100, 300), s.command(200, 1200)
	s.process(203, 202, 0, 100) // shared memory counts too
	gone, err := RegisterCommand(s.watch.dir, 999)
	if err != nil {
		t.Fatal(err)
	}
	s.healthy(10 * time.Second)
	s.exhaust(time.Minute + DefaultMemorySample)
	if asked(t, large) == nil || asked(t, small) != nil {
		t.Fatalf("requests: 1,200 MiB %+v, 300 MiB %+v; want the first only", asked(t, large), asked(t, small))
	}
	s.exhaust(55 * time.Second)
	if asked(t, small) != nil {
		t.Fatal("the next command was stopped before another 60 seconds")
	}
	s.exhaust(DefaultMemorySample)
	if asked(t, small) == nil {
		t.Error("the next command was not stopped after another 60 seconds")
	}
	if asked(t, gone) != nil {
		t.Error("a command whose prefix is gone was asked to stop")
	}
}

// #815 AC-6, EC-4: with no command running, nothing is stopped, and a command that starts later has 60
// seconds of its own.
func TestMemoryWatchWithNoCommand(t *testing.T) {
	s := newMemSim(t)
	s.process(50, 1, 1700, 0) // the CLI, or a check
	s.healthy(10 * time.Second)
	s.exhaust(2*time.Minute + DefaultMemorySample)
	entries, err := os.ReadDir(s.watch.dir)
	if err != nil || len(entries) != 0 || s.logs.Len() != 0 {
		t.Errorf("files %v, %v, log %q; want nothing asked", entries, err, s.logs.String())
	}
	c := s.command(100, 10)
	s.exhaust(DefaultMemorySample)
	if asked(t, c) != nil {
		t.Error("a command that has just started was asked to stop")
	}
}

// #815: a stop that cannot be asked for is logged, and tried again at the next reading.
func TestMemoryWatchTriesAgain(t *testing.T) {
	s := newMemSim(t)
	c := s.command(100, 1000)
	blocked := c.request() + ".tmp" // a directory where the request is written first
	if err := os.MkdirAll(filepath.Join(blocked, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	s.healthy(10 * time.Second)
	s.exhaust(time.Minute + DefaultMemorySample)
	if asked(t, c) != nil || !strings.Contains(s.logs.String(), "no command could be asked to stop") {
		t.Fatalf("log = %s, want the failure", s.logs.String())
	}
	if err := os.RemoveAll(blocked); err != nil {
		t.Fatal(err)
	}
	s.exhaust(DefaultMemorySample)
	if asked(t, c) == nil {
		t.Error("not asked again at the next reading")
	}
}

// #831, NFR-2 of #808: a registration that cannot be read or parsed is logged and passed over, and the
// valid command is still asked to stop, on time.
func TestMemoryWatchPassesOverABadRegistration(t *testing.T) {
	for name, write := range map[string]func(path string) error{
		"not JSON":   func(p string) error { return os.WriteFile(p, []byte("{"), 0o600) },
		"unreadable": func(p string) error { return os.Mkdir(p, 0o700) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newMemSim(t)
			c := s.command(100, 1000)
			bad := runningPrefix + "0" + runningSuffix // listed before the valid one
			if err := write(filepath.Join(s.watch.dir, bad)); err != nil {
				t.Fatal(err)
			}
			s.healthy(10 * time.Second)
			s.exhaust(time.Minute + DefaultMemorySample)
			if asked(t, c) == nil {
				t.Error("the valid command was not asked to stop")
			}
			if log := s.logs.String(); !strings.Contains(log, "a registered command cannot be read") || !strings.Contains(log, bad) {
				t.Errorf("log = %s, want the bad registration named", log)
			}
		})
	}
}

// #815: a command that has ended leaves neither its registration nor a request behind.
func TestARegisteredCommandEnds(t *testing.T) {
	s := newMemSim(t)
	c := s.command(100, 1000)
	s.healthy(10 * time.Second)
	s.exhaust(time.Minute + DefaultMemorySample)
	if asked(t, c) == nil {
		t.Fatal("not asked to stop")
	}
	c.Done()
	if entries, err := os.ReadDir(s.watch.dir); err != nil || len(entries) != 0 {
		t.Errorf("files = %v, %v; want none", entries, err)
	}
	if _, err := RegisterCommand(filepath.Join(t.TempDir(), "gone"), 1); err == nil {
		t.Error("registered a command in a directory that does not exist")
	}
}

// #815 EC-1, NFR-3: a call whose job has no known limit has no memory watch.
func TestNoMemoryWatchWithoutALimit(t *testing.T) {
	for _, w := range []*MemoryWatch{nil, {}} {
		if c := newCallWatch(&hookFiles{dir: t.TempDir(), prefix: "p"}, w, nil, time.Hour, time.Now); c.memory != nil {
			t.Errorf("%+v: the memory is watched", w)
		}
	}
}
