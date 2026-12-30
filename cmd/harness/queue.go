package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
)

// queueService is the service of the queue pass (ai/queued, #711), made from the engine of the job, or nil,
// logged, when the pass must not run: the agents are not loaded (engine is nil), or HARNESS_PAUSED has no
// value. A workflow file that does not pass the variable must not have the pass label or fail tickets while
// the kill switch may be on. With the switch on the pass runs, and finds nothing due. ensure creates a
// label the repository lacks.
func queueService(engine *dispatch.Service, paused string, ensure func(ctx context.Context, name string) error, log *slog.Logger) *dispatch.Service {
	if strings.TrimSpace(paused) == "" {
		log.Info("ai/queued is left as it is", "cause", "HARNESS_PAUSED is not passed to this step (the harness workflow must set it)")
		return nil
	}
	if engine == nil {
		log.Warn("ai/queued is left as it is", "cause", "the agents are not loaded")
		return nil
	}
	q := *engine
	q.Paused, q.EnsureAgentLabel = isTrue(paused), ensure
	return &q
}

// reconcileQueued runs the board sync of the reconcile between the two halves of the queue pass: only a
// ticket queued before it can be reported as never started. Without a service only the sync runs.
func reconcileQueued(ctx context.Context, queue *dispatch.Service, stdout io.Writer, sync func() error) error {
	if queue == nil {
		return sync()
	}
	before := queue.QueuedBefore(ctx)
	if err := sync(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(stdout, "failed %d queued ticket(s)\n", queue.QueueTickets(ctx, before))
	return err
}
