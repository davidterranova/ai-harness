package workflow

import (
	"errors"
	"fmt"
	"sort"
)

// CheckImmutable enforces D10: a workflow file published on the base revision never changes. It
// may be removed, which CheckImmutable returns: removing a version is safe only once no open
// ticket is pinned to it, which `harness workflows --base` checks across the onboarded
// repositories. base and current map a file path to its content.
func CheckImmutable(base, current map[string][]byte) (removed []string, err error) {
	paths := make([]string, 0, len(base))
	for p := range base {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var errs []error
	for _, p := range paths {
		now, ok := current[p]
		switch {
		case !ok:
			removed = append(removed, p)
		case string(now) != string(base[p]):
			errs = append(errs, fmt.Errorf("%s: a published workflow version cannot change; add a new version instead", p))
		}
	}
	return removed, errors.Join(errs...)
}
