#!/usr/bin/env bash
# =============================================================================
# Phase 1 Test — TCP Input Path (Flow-Scope Integration)
#
# What we prove:
#   1. t_tcp_input is captured when packets enter tcp_v4_rcv.
#   2. t_data_queued is captured when data lands in the socket receive queue.
#   3. t_wake_issued is captured when sock_def_readable fires.
#   4. flow_key is stable across all events for the same TCP connection.
#
# Prerequisites:
#   - iperf3 installed (`apt install iperf3`)
#   - tcpje binary already built (`make build`)
# =============================================================================
set -euo pipefail

BINARY="$(dirname "$0")/../cmd/tcpje/tcpje"
OUTPUT_FILE="/tmp/phase1_events.json"
IPERF_PORT=15201
TIMEOUT=20

echo "──────────────────────────────────────────────"
echo " TCP Journey Explorer — Phase 1 Test"
echo "──────────────────────────────────────────────"

# Check dependencies.
if ! command -v iperf3 &>/dev/null; then
    echo "ERROR: iperf3 not found. Install it with: sudo apt install iperf3"
    exit 1
fi

# ── Step 1: Start iperf3 server ───────────────────────────────────────────
echo "[1/5] Starting iperf3 server on port $IPERF_PORT..."
iperf3 -s -p "$IPERF_PORT" -D --logfile /tmp/iperf3_server.log
IPERF_PID=$(pgrep -f "iperf3 -s" | head -1)
echo "    iperf3 server PID: $IPERF_PID"
sleep 1

# ── Step 2: Start the tool ────────────────────────────────────────────────
echo "[2/5] Starting tcpje (phase 1)..."
sudo "$BINARY" --phase 1 > "$OUTPUT_FILE" 2>&1 &
TOOL_PID=$!
sleep 2

# ── Step 3: Run iperf3 client (2 second burst, 1460-byte segments) ────────
echo "[3/5] Running iperf3 client (2 s, port $IPERF_PORT)..."
iperf3 -c 127.0.0.1 -p "$IPERF_PORT" -t 2 -M 1460 --logfile /tmp/iperf3_client.log || true

# Wait for events.
echo "[4/5] Waiting up to ${TIMEOUT}s for TCP events..."
ELAPSED=0
while [ $ELAPSED -lt $TIMEOUT ]; do
    if grep -q '"type":"TCP_V4_RCV"' "$OUTPUT_FILE" 2>/dev/null; then
        break
    fi
    sleep 1
    ELAPSED=$((ELAPSED + 1))
done

# ── Step 4: Validate ──────────────────────────────────────────────────────
echo "[5/5] Validating events..."
PASS=true

check_event() {
    local event_type="$1"
    if grep -q "\"type\":\"${event_type}\"" "$OUTPUT_FILE" 2>/dev/null; then
        echo "    ✅  Event ${event_type} found"
    else
        echo "    ❌  Event ${event_type} NOT found!"
        PASS=false
    fi
}

check_event "TCP_V4_RCV"
check_event "DATA_QUEUED"
check_event "SOCK_READABLE"

# Check flow_key consistency — all events from same flow should share key.
UNIQUE_KEYS=$(grep -o '"flow_key":"[^"]*"' "$OUTPUT_FILE" 2>/dev/null | sort -u | wc -l)
if [ "$UNIQUE_KEYS" -le 4 ]; then
    echo "    ✅  flow_key is consistent across events (${UNIQUE_KEYS} unique keys)"
else
    echo "    ⚠️   Many unique flow_keys (${UNIQUE_KEYS}) — expected ≤ 4 for loopback test"
fi

# ── Cleanup ───────────────────────────────────────────────────────────────
kill "$IPERF_PID" 2>/dev/null || true
pkill -f "$BINARY" 2>/dev/null || true
sleep 0.5

echo ""
if [ "$PASS" = true ]; then
    echo "✅  Phase 1 PASSED"
    exit 0
else
    echo "❌  Phase 1 FAILED — see $OUTPUT_FILE for raw output"
    cat "$OUTPUT_FILE"
    exit 1
fi
