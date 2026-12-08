package workflow

import (
	"errors"
	"fmt"
	"sort"
)

// CheckImmutable enforces D10: every workflow file published on the base revision must still exist
// with the same content. base and current map a file path to its content.
func CheckImmutable(base, current map[string][]byte) error {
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
			errs = append(errs, fmt.Errorf("%s: a published workflow version cannot be removed here", p))
		case string(now) != string(base[p]):
			errs = append(errs, fmt.Errorf("%s: a published workflow version cannot change; add a new version instead", p))
		}
	}
	return errors.Join(errs...)
}
