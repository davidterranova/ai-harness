//go:build !linux

package agent

// heldBelow finds no command: outside Linux there is no cgroup, so no job memory limit to watch.
func heldBelow([]*RunningCommand) map[int]int64 { return nil }
