# Makefile for TCP Journey Explorer
#
# Targets:
#   make bpf          — compile eBPF programs to .o with clang
#   make generate     — run bpf2go to produce Go bindings
#   make build        — build the tcpje binary
#   make all          — bpf + generate + build
#   make test-phase0  — build + run phase 0 test
#   make test-phase1  — build + run phase 1 test
#   make test-phase2  — build + run phase 2 test
#   make clean        — remove generated artefacts

.PHONY: all bpf generate build clean run run-tui test-phase0 test-phase1 test-phase2

# ── Paths ──────────────────────────────────────────────────────────────────
BPF_DIR      := bpf
CMD_DIR      := cmd/tcpje
INT_BPF_DIR  := internal/bpf
TESTS_DIR    := tests
BINARY       := $(CMD_DIR)/tcpje

# ── Compiler ───────────────────────────────────────────────────────────────
CLANG        := clang
# -D__TARGET_ARCH_x86 needed for vmlinux.h on x86_64.
# Adjust for arm64: -D__TARGET_ARCH_arm64
CLANG_FLAGS  := \
    -target bpf            \
    -O2 -g                 \
    -Wall -Werror          \
    -D__TARGET_ARCH_x86    \
    -I$(BPF_DIR)           \
    -I/usr/include/bpf     \
    -I/usr/include

# ── BPF source → object mapping ────────────────────────────────────────────
# Phase 0
PHASE0_SRC   := $(BPF_DIR)/sched_syscalls.bpf.c
PHASE0_OBJ   := $(BPF_DIR)/sched_syscalls.bpf.o

# Phase 1
PHASE1_SRC   := $(BPF_DIR)/tcp_input.bpf.c
PHASE1_OBJ   := $(BPF_DIR)/tcp_input.bpf.o

# Phase 2
PHASE2_SRC   := $(BPF_DIR)/irq_softirq_napi.bpf.c
PHASE2_OBJ   := $(BPF_DIR)/irq_softirq_napi.bpf.o

ALL_OBJS     := $(PHASE0_OBJ) $(PHASE1_OBJ) $(PHASE2_OBJ)

HEADERS      := $(BPF_DIR)/common.h $(BPF_DIR)/maps.h

# ── Rules ──────────────────────────────────────────────────────────────────

all: bpf generate build

# Compile each phase independently so failures are easy to isolate.
bpf: $(ALL_OBJS)

$(BPF_DIR)/%.bpf.o: $(BPF_DIR)/%.bpf.c $(HEADERS)
	@echo "[clang] $< → $@"
	$(CLANG) $(CLANG_FLAGS) -c $< -o $@

# Generate Go bindings by compiling the .bpf.c sources via bpf2go.
# bpf2go runs clang internally — it takes .c source, NOT .o files.
# This target does NOT depend on `bpf`; they are independent paths.
generate:
	@echo "[bpf2go] generating Go bindings..."
	cd $(INT_BPF_DIR) && go generate ./...

# Build the binary (depends on generate so Go bindings exist).
build: generate
	@echo "[go build] $(BINARY)"
	cd $(CMD_DIR) && go build -o tcpje .

# Ensure vmlinux.h is present (generated from the running kernel's BTF).
vmlinux:
	@echo "[bpftool] generating vmlinux.h from running kernel BTF"
	bpftool btf dump file /sys/kernel/btf/vmlinux format c > $(BPF_DIR)/vmlinux.h
	@echo "vmlinux.h written to $(BPF_DIR)/vmlinux.h"

# Remove all generated files.
clean:
	rm -f $(ALL_OBJS)
	rm -f $(INT_BPF_DIR)/*_bpfeb.go $(INT_BPF_DIR)/*_bpfel.go
	rm -f $(INT_BPF_DIR)/*.o
	rm -f $(CMD_DIR)/*.o
	rm -f $(BINARY)

# Run the tool directly (phase 0 only by default).
run: all
	sudo $(BINARY) --phase 0

# Run the TUI mode with phase 4 enabled
run-tui: all
	sudo $(BINARY) -phase 4 -tui

# ── Phase test targets ──────────────────────────────────────────────────────
test-phase0: build
	@echo "=== Running Phase 0 test ==="
	@chmod +x $(TESTS_DIR)/phase0_test.sh
	@sudo bash $(TESTS_DIR)/phase0_test.sh

test-phase1: build
	@echo "=== Running Phase 1 test ==="
	@chmod +x $(TESTS_DIR)/phase1_test.sh
	@sudo bash $(TESTS_DIR)/phase1_test.sh

test-phase2: build
	@echo "=== Running Phase 2 test ==="
	sudo bash tests/phase2_test.sh
	@sudo bash $(TESTS_DIR)/phase2_test.sh

# Run phase 3 test (Core Migration)
test-phase3: build
	@echo "=== Running Phase 3 test ==="
	sudo bash tests/phase3_test.sh

# Run phase 4 test (Memory & Queues)
test-phase4: build
	@echo "=== Running Phase 4 test ==="
	sudo bash tests/phase4_test.sh
