package dispatch

import "context"

// baseKey is the context key of a run's base.
type baseKey struct{}

// WithBase is ctx carrying base, the branch the run's pull request targets (#461): workBase for a
// ticket's state runs, the pull request's base for a run on an existing one. A run sets it once its
// checkout is prepared; its agent calls (agent.Request.Base) and its checks (RunBase, read by the check
// runner) take it from there, so a run's base never reaches another run of the same job, and nothing an
// agent does can change it.
func WithBase(ctx context.Context, base string) context.Context {
	return context.WithValue(ctx, baseKey{}, base)
}

// RunBase is the base of the run ctx belongs to; "" outside a run that settled one, and the check
// runner then sets no HARNESS_BASE (EC-5).
func RunBase(ctx context.Context) string {
	b, _ := ctx.Value(baseKey{}).(string)
	return b
}
