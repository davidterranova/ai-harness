//go:build linux && (amd64 || arm64)

package sandbox

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

// The BPF instructions and seccomp constants the filter uses (linux/filter.h, linux/seccomp.h).
const (
	bpfLD  = 0x00
	bpfW   = 0x00
	bpfABS = 0x20
	bpfJMP = 0x05
	bpfJEQ = 0x10
	bpfJGE = 0x30
	bpfK   = 0x00
	bpfRET = 0x06

	seccompRetAllow = 0x7fff0000
	seccompRetErrno = 0x00050000
	seccompRetKill  = 0x80000000

	prSetNoNewPrivs   = 38
	prSetSeccomp      = 22
	seccompModeFilter = 2

	afUnix = 1
)

type sockFilter struct {
	Code uint16
	Jt   uint8
	Jf   uint8
	K    uint32
}

type sockFprog struct {
	Len    uint16
	Filter *sockFilter
}

func stmt(code uint16, k uint32) sockFilter { return sockFilter{Code: code, K: k} }

func jump(code uint16, k uint32, jt, jf uint8) sockFilter {
	return sockFilter{Code: code, Jt: jt, Jf: jf, K: k}
}

// filter is the seccomp program of a sandboxed command (TD-1): socket(AF_UNIX, …) fails with EPERM, so
// no host socket can be reached (EC-14); ptrace, process_vm_readv and process_vm_writev fail, so the
// command cannot drive the bridge; io_uring_setup fails. A foreign architecture is killed.
func filter() []sockFilter {
	eperm := uint32(seccompRetErrno | uint32(syscall.EPERM))
	prog := []sockFilter{
		stmt(bpfLD|bpfW|bpfABS, 4), // seccomp_data.arch
		jump(bpfJMP|bpfJEQ|bpfK, auditArch, 1, 0),
		stmt(bpfRET|bpfK, seccompRetKill),
		stmt(bpfLD|bpfW|bpfABS, 0), // seccomp_data.nr
	}
	if x32Bit != 0 {
		prog = append(prog, jump(bpfJMP|bpfJGE|bpfK, x32Bit, 0, 1), stmt(bpfRET|bpfK, eperm))
	}
	for _, nr := range deniedSyscalls {
		prog = append(prog, jump(bpfJMP|bpfJEQ|bpfK, nr, 0, 1), stmt(bpfRET|bpfK, eperm))
	}
	// socket(domain, …): args[0] is at offset 16; its low 32 bits on a little-endian machine.
	prog = append(prog,
		jump(bpfJMP|bpfJEQ|bpfK, sysSocket, 0, 3),
		stmt(bpfLD|bpfW|bpfABS, 16),
		jump(bpfJMP|bpfJEQ|bpfK, afUnix, 0, 1),
		stmt(bpfRET|bpfK, eperm),
		stmt(bpfRET|bpfK, seccompRetAllow),
	)
	return prog
}

// ExecFiltered replaces the process with argv[0] (a path) under the seccomp filter and no_new_privs.
// It returns only on failure.
func ExecFiltered(argv, env []string) error {
	runtime.LockOSThread()
	if _, _, e := syscall.RawSyscall6(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0, 0, 0, 0); e != 0 {
		return fmt.Errorf("set no_new_privs: %w", e)
	}
	prog := filter()
	fprog := sockFprog{Len: uint16(len(prog)), Filter: &prog[0]}
	if _, _, e := syscall.RawSyscall6(syscall.SYS_PRCTL, prSetSeccomp, seccompModeFilter, uintptr(unsafe.Pointer(&fprog)), 0, 0, 0); e != 0 {
		return fmt.Errorf("install the seccomp filter: %w", e)
	}
	runtime.KeepAlive(prog)
	return syscall.Exec(argv[0], argv, env)
}

// SetNotDumpable makes the process non-dumpable, so a process of the same user cannot read its memory
// or its /proc files.
func SetNotDumpable() error {
	if _, _, e := syscall.RawSyscall6(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, 0, 0, 0, 0, 0); e != 0 {
		return fmt.Errorf("set not dumpable: %w", e)
	}
	return nil
}
