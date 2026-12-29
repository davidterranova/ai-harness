package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
)

// reconcileParts runs the steps of the reconcile on the parts of split tickets. engine merges the ready
// parts and starts the waiting ones under `auto`; it is nil when the agents are not loaded. paused is the
// value of HARNESS_PAUSED, which holds these two steps only (TD-9 of #688). A step that fails does not keep
// the others from running; the errors are returned together.
func reconcileParts(ctx context.Context, pd dispatch.PartsDone, engine *dispatch.Service, paused string, log *slog.Logger) error {
	held := partsHeld(paused)
	if engine == nil {
		held = "the agents are not loaded"
	}
	if held != "" {
		log.Warn("the reconcile merges no part and starts no waiting part", "cause", held)
	}
	var errs []error
	step := func(what string, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", what, err))
		}
	}
	// Closes the parts whose pull request merged into a branch other than the default one while no run was
	// looking.
	step("merged parts", pd.CloseMerged(ctx))
	// Merges the parts whose last condition cleared while no agents job ran (#696), all of them before the
	// catch-up below moves the heads of the others.
	if held == "" {
		step("ready parts", engine.MergeReadyParts(ctx, pd.Copy))
	}
	// Merges the parent branch into the parts left behind it, whatever moved it.
	step("parts behind their parent branch", pd.CatchUp(ctx))
	// Closes the split tickets whose last part closed while no run was looking.
	step("split tickets", pd.CheckOpen(ctx))
	if held == "" {
		step("waiting parts", engine.StartWaitingParts(ctx))
	}
	return errors.Join(errs...)
}

// partsHeld is why a value of HARNESS_PAUSED keeps the reconcile from merging and starting parts, "" when it
// does not. An absent or empty value holds them: a workflow file that does not pass the variable must not
// bypass the kill switch (A-7 of #688).
func partsHeld(paused string) string {
	switch {
	case strings.TrimSpace(paused) == "":
		return "HARNESS_PAUSED is not passed to the reconcile (the harness workflow must set it)"
	case isTrue(paused):
		return "HARNESS_PAUSED is set"
	}
	return ""
}
