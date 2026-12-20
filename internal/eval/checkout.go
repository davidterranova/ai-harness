// Package eval replays agent runs with a candidate configuration. Only cmd/harness imports it; it
// imports no platform adapter.
package eval

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// CheckoutSpec says which commit a replayed review looked at, and the base branch as at the review. A
// spec without a pull request is a refinement's: the base branch (the default one) as at the run.
type CheckoutSpec struct {
	URL   string             // the repository's clone URL
	Creds gitops.Credentials // one-off auth header, never written to .git/config (NFR-1)
	Pull  int64              // the pull request number: refs/pull/<n>/head is fetched; 0 for none
	Base  string             // the pull request's base branch
	Head  string             // the review marker's head= commit, "" when it has none (FR-6)
	// Submitted is when the review was submitted: the cutoff of the inferred commit.
	Submitted time.Time
	// Started is when the original run started: the cutoff of origin/<base> (O-4).
	Started time.Time
	// FromStart checks out the commit the pull request's branch started from instead of a reviewed one:
	// the common ancestor of origin/<base> at Started and refs/pull/<n>/head (an implementer's first
	// run, #402 FR-2). Head and Submitted are not used.
	FromStart bool
}

// Scratch is a replay's checkout: the commit the original run saw, checked out detached, and
// origin/<base> set to the base branch as at the run, so `git diff origin/<base>...HEAD` is the
// original change (FR-8).
type Scratch struct {
	Dir  string
	Repo gitops.Repo
	// Commit is the commit checked out, BaseCommit the one origin/<base> points at.
	Commit, BaseCommit string
	// Inferred is set when the commit was not recorded (no head=) and was taken from the pull request's
	// head ref before the review's submission (FR-6).
	Inferred bool
}

// Prepare clones the repository into a new scratch directory, fetches refs/pull/<n>/head, checks out
// the commit the original review saw and sets origin/<base> to the base branch at the run's start
// (FR-5, FR-6, FR-8). The cleanup it returns removes the directory; on an error the directory is
// already removed.
func Prepare(ctx context.Context, spec CheckoutSpec) (Scratch, func() error, error) {
	dir, err := os.MkdirTemp("", "harness-eval-*")
	if err != nil {
		return Scratch{}, nil, fmt.Errorf("scratch directory: %w", err)
	}
	cleanup := func() error { return os.RemoveAll(dir) }
	sc, err := prepareIn(ctx, dir, spec)
	if err != nil {
		return Scratch{}, nil, errors.Join(err, cleanup())
	}
	return sc, cleanup, nil
}

func prepareIn(ctx context.Context, dir string, spec CheckoutSpec) (Scratch, error) {
	if err := gitops.Clone(ctx, spec.URL, dir, 0, spec.Creds); err != nil {
		return Scratch{}, fmt.Errorf("clone into the scratch directory: %w", err)
	}
	repo := gitops.Repo{Dir: dir, ForgeURL: spec.URL, Credentials: spec.Creds}
	if spec.Pull == 0 {
		return checkoutBase(ctx, dir, repo, spec)
	}
	pullRef := fmt.Sprintf("refs/pull/%d/head", spec.Pull)
	if err := repo.FetchRef(ctx, pullRef, pullRef); err != nil {
		return Scratch{}, fmt.Errorf("fetch %s: %w", pullRef, err)
	}
	if spec.FromStart {
		return startIn(ctx, Scratch{Dir: dir, Repo: repo}, spec, pullRef)
	}
	sc := Scratch{Dir: dir, Repo: repo, Commit: spec.Head}
	if sc.Commit == "" {
		commit, err := repo.LastCommitBefore(ctx, pullRef, spec.Submitted, false)
		if err != nil {
			return Scratch{}, fmt.Errorf("commit of pull request #%d before its review: %w", spec.Pull, err)
		}
		sc.Commit, sc.Inferred = commit, true
	}
	if err := repo.CheckoutDetached(ctx, sc.Commit); err != nil {
		return Scratch{}, fmt.Errorf("check out the reviewed commit of pull request #%d: %w", spec.Pull, err)
	}
	baseRef := "refs/remotes/origin/" + spec.Base
	base, err := repo.LastCommitBefore(ctx, baseRef, spec.Started, true)
	if err != nil {
		return Scratch{}, fmt.Errorf("%s before the run: %w", spec.Base, err)
	}
	if err := repo.SetRef(ctx, baseRef, base); err != nil {
		return Scratch{}, fmt.Errorf("set origin/%s to the run's base: %w", spec.Base, err)
	}
	sc.BaseCommit = base
	return sc, nil
}

// startIn checks out the commit the pull request's branch started from: the common ancestor of the
// base branch at the run's start and refs/pull/<n>/head (FR-2). A start commit missing from the
// pull request's history is an error, so the run is skipped with it (EC-2).
func startIn(ctx context.Context, sc Scratch, spec CheckoutSpec, pullRef string) (Scratch, error) {
	repo := sc.Repo
	baseRef := "refs/remotes/origin/" + spec.Base
	base, err := repo.LastCommitBefore(ctx, baseRef, spec.Started, true)
	if err != nil {
		return Scratch{}, fmt.Errorf("%s before the run: %w", spec.Base, err)
	}
	start, err := repo.CommonAncestor(ctx, base, pullRef)
	if err != nil {
		return Scratch{}, fmt.Errorf("the start commit of pull request #%d is not in the history of %s: %w", spec.Pull, pullRef, err)
	}
	if err := repo.CheckoutDetached(ctx, start); err != nil {
		return Scratch{}, fmt.Errorf("check out the start commit of pull request #%d: %w", spec.Pull, err)
	}
	if err := repo.SetRef(ctx, baseRef, base); err != nil {
		return Scratch{}, fmt.Errorf("set origin/%s to the run's base: %w", spec.Base, err)
	}
	sc.Commit, sc.BaseCommit = start, base
	return sc, nil
}

// checkoutBase checks out the base branch as at the run's start, detached, with origin/<base> set to
// it: what a refinement read (#403).
func checkoutBase(ctx context.Context, dir string, repo gitops.Repo, spec CheckoutSpec) (Scratch, error) {
	baseRef := "refs/remotes/origin/" + spec.Base
	base, err := repo.LastCommitBefore(ctx, baseRef, spec.Started, true)
	if err != nil {
		return Scratch{}, fmt.Errorf("%s before the run: %w", spec.Base, err)
	}
	if err := repo.CheckoutDetached(ctx, base); err != nil {
		return Scratch{}, fmt.Errorf("check out %s as at the run: %w", spec.Base, err)
	}
	if err := repo.SetRef(ctx, baseRef, base); err != nil {
		return Scratch{}, fmt.Errorf("set origin/%s to the run's base: %w", spec.Base, err)
	}
	return Scratch{Dir: dir, Repo: repo, Commit: base, BaseCommit: base}, nil
}
