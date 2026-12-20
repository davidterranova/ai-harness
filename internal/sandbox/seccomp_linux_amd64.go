package sandbox

// The syscall numbers of linux/amd64 the filter matches.
const (
	auditArch = 0xc000003e // AUDIT_ARCH_X86_64
	x32Bit    = 0x40000000 // the x32 ABI's syscalls, refused whole
	sysSocket = 41
)

var deniedSyscalls = []uint32{
	101, // ptrace
	310, // process_vm_readv
	311, // process_vm_writev
	425, // io_uring_setup
}
