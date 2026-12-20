package sandbox

// The syscall numbers of linux/arm64 the filter matches.
const (
	auditArch = 0xc00000b7 // AUDIT_ARCH_AARCH64
	x32Bit    = 0          // no second ABI
	sysSocket = 198
)

var deniedSyscalls = []uint32{
	117, // ptrace
	270, // process_vm_readv
	271, // process_vm_writev
	425, // io_uring_setup
}
