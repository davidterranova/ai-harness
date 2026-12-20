//go:build !(linux && (amd64 || arm64))

package sandbox

import "errors"

// errUnsupported: the sandbox runs on linux/amd64 and linux/arm64 only (TD-6); Probe fails closed
// before anything gets here.
var errUnsupported = errors.New("the sandbox needs linux/amd64 or linux/arm64")

// ExecFiltered fails: there is no seccomp filter on this platform.
func ExecFiltered(argv, env []string) error { return errUnsupported }

// SetNotDumpable fails: there is no prctl on this platform.
func SetNotDumpable() error { return errUnsupported }
