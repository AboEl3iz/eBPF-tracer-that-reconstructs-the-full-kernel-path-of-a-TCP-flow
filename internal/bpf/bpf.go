package bpf

// bpf2go compiles each .bpf.c source file with clang and generates Go
// bindings (structs + embedded .o bytes) for both little-endian (bpfel)
// and big-endian (bpfeb) targets.
//
// Run `make generate` from the project root, which calls:
//   go generate ./internal/bpf/...
//
// The flags after `--` are passed directly to clang.
// NOTE: bpf2go takes a .c source file, NOT a pre-compiled .o.

//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -type journey_event SchedSyscalls ../../bpf/sched_syscalls.bpf.c -- -target bpf -O2 -g -D__TARGET_ARCH_x86 -I../../bpf -I/usr/include/bpf -I/usr/include
//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -type journey_event TcpInput ../../bpf/tcp_input.bpf.c -- -target bpf -O2 -g -D__TARGET_ARCH_x86 -I../../bpf -I/usr/include/bpf -I/usr/include
//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -type journey_event IrqSoftirqNapi ../../bpf/irq_softirq_napi.bpf.c -- -target bpf -O2 -g -D__TARGET_ARCH_x86 -I../../bpf -I/usr/include/bpf -I/usr/include
//go:generate go run github.com/cilium/ebpf/cmd/bpf2go -type journey_event Memory ../../bpf/memory.bpf.c -- -target bpf -O2 -g -D__TARGET_ARCH_x86 -I../../bpf -I/usr/include/bpf -I/usr/include
