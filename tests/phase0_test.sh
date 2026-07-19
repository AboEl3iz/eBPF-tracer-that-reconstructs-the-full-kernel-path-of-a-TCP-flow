#!/usr/bin/env bash
# =============================================================================
# Phase 0 Test — Scheduler & Syscall Skeleton
#
# What we prove:
#   1. The ring buffer pipeline delivers events to Go userspace.
#   2. t_syscall_enter, t_sched_wakeup, t_sched_oncpu, t_syscall_return
#      are all non-zero.
#   3. rq_wait_ns = t_sched_oncpu - t_sched_wakeup is > 0 (the task blocked).
#
# Prerequisites: tcpje binary must be already built (`make build`).
# =============================================================================
set -euo pipefail

BINARY="$(cd "$(dirname "$0")/.." && pwd)/cmd/tcpje/tcpje"
OUTPUT_FILE="/tmp/phase0_events.json"
TIMEOUT=15  # seconds to wait for an event

echo "──────────────────────────────────────────────"
echo " TCP Journey Explorer — Phase 0 Test"
echo "──────────────────────────────────────────────"

# ── Step 1: Start a UDP receiver that will block on recvfrom ──────────────
echo "[1/4] Starting UDP receiver (will block on recvfrom)..."

# Write receiver script to a temp file to avoid heredoc PID issues.
RECV_SCRIPT=$(mktemp /tmp/phase0_recv_XXXXXX.py)
cat > "$RECV_SCRIPT" <<'PYEOF'
import socket, time, os, sys
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(('127.0.0.1', 19999))
# Print PID so the shell can capture it
print(os.getpid(), flush=True)
# Sleep so the tracer can attach before recvfrom blocks
time.sleep(3)
data, _ = s.recvfrom(1024)
print(f"Received: {data}", flush=True)
PYEOF

# Start receiver and capture its PID from stdout.
python3 "$RECV_SCRIPT" &
PYTHON_BGPID=$!

# Give python a moment to print its PID to stdout.
sleep 0.3
# Read the PID that python printed to the terminal.
# Since python writes to its own stdout (connected to terminal), capture via proc.
RECV_PID=$(ps --ppid $$ -o pid= | grep -v $$ | tail -1 || echo $PYTHON_BGPID)
# Simpler: just use the bash-assigned PID of the background process.
RECV_PID=$PYTHON_BGPID
echo "    UDP receiver PID: $RECV_PID"

# ── Step 2: Start the tool, capturing output ──────────────────────────────
echo "[2/4] Starting tcpje (phase 0, pid filter: $RECV_PID)..."
> "$OUTPUT_FILE"  # truncate
sudo "$BINARY" --phase 0 --pid "$RECV_PID" >> "$OUTPUT_FILE" 2>&1 &
TOOL_PID=$!
echo "    tcpje PID: $TOOL_PID"

# Allow time for eBPF programs to attach (needs ~1 s on most systems).
sleep 3

# ── Step 3: Send the trigger packet ──────────────────────────────────────
echo "[3/4] Sending trigger UDP packet..."
python3 -c "
import socket
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.sendto(b'hello-phase0', ('127.0.0.1', 19999))
"

# Wait for events to appear in the output.
echo "    Waiting up to ${TIMEOUT}s for events..."
ELAPSED=0
while [ $ELAPSED -lt $TIMEOUT ]; do
    if grep -q '"type":"SYSCALL_EXIT"' "$OUTPUT_FILE" 2>/dev/null; then
        echo "    Event found after ${ELAPSED}s"
        break
    fi
    sleep 1
    ELAPSED=$((ELAPSED + 1))
done

# ── Step 4: Validate output ───────────────────────────────────────────────
echo "[4/4] Validating events..."
echo "--- Raw output ---"
cat "$OUTPUT_FILE" || true
echo "--- End raw ---"
PASS=true

check_field() {
    local field="$1"
    local desc="$2"
    # Match field followed by a non-zero value (not "0," or "0}")
    if grep -qP "\"${field}\":[1-9]" "$OUTPUT_FILE" 2>/dev/null; then
        echo "    ✅  ${desc} (${field}) — non-zero value found"
    else
        echo "    ❌  ${desc} (${field}) — missing or zero!"
        PASS=false
    fi
}

check_field "t_syscall_enter"  "Syscall enter timestamp"
check_field "t_sched_wakeup"   "Scheduler wakeup timestamp"
check_field "t_sched_oncpu"    "Scheduler on-CPU timestamp"
check_field "t_syscall_return" "Syscall return timestamp"
check_field "rq_wait_ns"       "Runqueue wait (rq_wait_ns)"

# ── Cleanup ───────────────────────────────────────────────────────────────
rm -f "$RECV_SCRIPT"
kill "$RECV_PID" 2>/dev/null || true
sleep 0.2
sudo kill "$TOOL_PID" 2>/dev/null || true

echo ""
if [ "$PASS" = true ]; then
    echo "✅  Phase 0 PASSED"
    exit 0
else
    echo "❌  Phase 0 FAILED — see $OUTPUT_FILE for raw output"
    exit 1
fi
