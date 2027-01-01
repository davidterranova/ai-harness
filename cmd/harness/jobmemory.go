package main

import (
	"log/slog"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/jobmem"
)

// jobMemory is the job's memory and its limit in bytes, read once at the job's start from the system's files
// under root (#815, TD-12 of #808). Without a limit, or with one that cannot be read, it is nil and 0: the
// job runs, no command is stopped for memory and no agent is told a limit.
func jobMemory(root string, log *slog.Logger) (*jobmem.Memory, int64) {
	mem, err := jobmem.Find(root)
	if err != nil {
		log.Info("the job's memory limit is not known: no command is stopped for memory", "error", err)
		return nil, 0
	}
	if mem == nil {
		log.Info("the job has no memory limit: no command is stopped for memory")
		return nil, 0
	}
	log.Info("job memory", "limit", jobmem.MiB(mem.Limit))
	return mem, mem.Limit
}
