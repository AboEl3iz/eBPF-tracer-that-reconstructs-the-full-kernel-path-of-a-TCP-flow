#!/usr/bin/env bash
# =============================================================================
# Phase 3 Test — Core Migration & CPU Accounting
#
# What we prove:
#   1. The `migrated` flag is correctly set to 1 when a cross-core wakeup occurs.
#   2. We can see MIGRATION PENALTY logs from the analyzer.
#
# Prerequisites: tcpje binary must be already built (`make build`).
# =============================================================================
set -euo pipefail

BINARY="$(cd "$(dirname "$0")/.." && pwd)/cmd/tcpje/tcpje"
OUTPUT_FILE="/tmp/phase3_events.log"
TIMEOUT=15

echo "──────────────────────────────────────────────"
echo " TCP Journey Explorer — Phase 3 Test"
echo "──────────────────────────────────────────────"

if ! command -v taskset &>/dev/null; then
    echo "ERROR: taskset not found."
    exit 1
fi

# Ensure we have at least 2 cores
CORES=$(nproc)
if [ "$CORES" -lt 2 ]; then
    echo "⚠️  System has only 1 core. Skipping migration test."
    exit 0
fi

# ── Step 1: Start listener pinned to Core 0 ───────────────────────────────
echo "[1/4] Starting UDP listener pinned to Core 0..."

RECV_SCRIPT=$(mktemp /tmp/phase3_recv_XXXXXX.py)
cat > "$RECV_SCRIPT" <<'PYEOF'
import socket, time, os, sys
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(('127.0.0.1', 8080))
print(os.getpid(), flush=True)
time.sleep(3) # Wait for tcpje to attach
data, _ = s.recvfrom(1024)
PYEOF

taskset -c 0 python3 "$RECV_SCRIPT" > /tmp/phase3_recv_pid.txt &
PYTHON_BGPID=$!
sleep 0.5
NC_PID=$(cat /tmp/phase3_recv_pid.txt)
echo "    Listener PID: $NC_PID"
sleep 1

# ── Step 2: Start tcpje ───────────────────────────────────────────────────
echo "[2/4] Starting tcpje (phase 3, tracking PID $NC_PID)..."
> "$OUTPUT_FILE"
sudo "$BINARY" --phase 0 --pid "$NC_PID" >> "$OUTPUT_FILE" 2>&1 &
TOOL_PID=$!
sleep 3

# ── Step 3: Send data pinned to Core 1 ────────────────────────────────────
echo "[3/4] Sending data from client pinned to Core 1..."
taskset -c 1 python3 -c "
import socket
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.sendto(b'hello cross-core', ('127.0.0.1', 8080))
"

# Wait for events to appear in the output.
echo "    Waiting up to ${TIMEOUT}s for MIGRATION PENALTY log..."
ELAPSED=0
while [ $ELAPSED -lt $TIMEOUT ]; do
    if grep -q "MIGRATION PENALTY" "$OUTPUT_FILE" 2>/dev/null; then
        break
    fi
    sleep 1
    ELAPSED=$((ELAPSED + 1))
done

# ── Step 4: Validate output ───────────────────────────────────────────────
echo "[4/4] Validating events..."
PASS=true

if grep -q "MIGRATION PENALTY" "$OUTPUT_FILE" 2>/dev/null; then
    echo "    ✅  MIGRATION PENALTY found in logs!"
    grep "MIGRATION PENALTY" "$OUTPUT_FILE" | head -n 3 | sed 's/^/        /'
else
    echo "    ❌  MIGRATION PENALTY NOT found!"
    PASS=false
fi

# ── Cleanup ───────────────────────────────────────────────────────────────
rm -f "$RECV_SCRIPT" /tmp/phase3_recv_pid.txt
kill "$NC_PID" 2>/dev/null || true
sudo pkill -f "$BINARY" 2>/dev/null || true
sleep 0.5

echo ""
if [ "$PASS" = true ]; then
    echo "✅  Phase 3 PASSED"
    exit 0
else
    echo "❌  Phase 3 FAILED — see $OUTPUT_FILE for raw output"
    cat "$OUTPUT_FILE"
    exit 1
fi
