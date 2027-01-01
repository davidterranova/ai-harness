package agent

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// heldBelow is, by the pid of each command's prefix that is alive, the anonymous and shared memory of the
// processes below it, in bytes.
func heldBelow(commands []*RunningCommand) map[int]int64 {
	procs := processes()
	children := map[int][]int{}
	for p, st := range procs {
		children[st.ppid] = append(children[st.ppid], p)
	}
	held := map[int]int64{}
	for _, c := range commands {
		if st, ok := procs[c.PID]; !ok || st.zombie() {
			continue
		}
		var sum int64
		for below := children[c.PID]; len(below) > 0; {
			p := below[0]
			below = append(below[1:], children[p]...)
			sum += heldBy(p)
		}
		held[c.PID] = sum
	}
	return held
}

// heldBy is the anonymous and shared memory of process pid, in bytes: RssAnon and RssShmem of its status; 0
// for one that has exited since.
func heldBy(pid int) int64 {
	b, err := os.ReadFile(filepath.Join(procDir, strconv.Itoa(pid), "status"))
	if err != nil {
		return 0
	}
	var sum int64
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line) // "RssAnon:  583680 kB"
		if len(f) < 2 || (f[0] != "RssAnon:" && f[0] != "RssShmem:") {
			continue
		}
		if kb, err := strconv.ParseInt(f[1], 10, 64); err == nil {
			sum += kb << 10
		}
	}
	return sum
}
