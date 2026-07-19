#!/usr/bin/env bash
# =============================================================================
# Phase 4 Test — Queues & Page Faults
#
# What we prove:
#   1. A virgin memory buffer passed to recv() causes page faults.
#   2. We can see `page_faults > 0` in the events.
#   3. We can see `acceptq_depth` recorded when accepting connections.
# =============================================================================
set -euo pipefail

BINARY="$(cd "$(dirname "$0")/.." && pwd)/cmd/tcpje/tcpje"
OUTPUT_FILE="/tmp/phase4_events.log"
TIMEOUT=15

echo "──────────────────────────────────────────────"
echo " TCP Journey Explorer — Phase 4 Test"
echo "──────────────────────────────────────────────"

# ── Step 1: Compile the virgin mmap C program ─────────────────────────────
C_SRC=$(mktemp /tmp/phase4_client_XXXXXX.c)
C_BIN=$(mktemp /tmp/phase4_client_XXXXXX.bin)

cat > "$C_SRC" <<'CEOF'
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <sys/socket.h>
#include <netinet/in.h>
#include <arpa/inet.h>
#include <sys/mman.h>

int main() {
    int sock = socket(AF_INET, SOCK_STREAM, 0);
    int opt = 1;
    setsockopt(sock, SOL_SOCKET, SO_REUSEADDR, &opt, sizeof(opt));

    struct sockaddr_in srv_addr = {0};
    srv_addr.sin_family = AF_INET;
    srv_addr.sin_addr.s_addr = inet_addr("127.0.0.1");
    srv_addr.sin_port = htons(9090);

    if (bind(sock, (struct sockaddr *)&srv_addr, sizeof(srv_addr)) < 0) {
        perror("bind");
        return 1;
    }
    if (listen(sock, 5) < 0) {
        perror("listen");
        return 1;
    }

    printf("%d\n", getpid());
    fflush(stdout);

    int client = accept(sock, NULL, NULL);
    if (client < 0) {
        perror("accept");
        return 1;
    }

    // Allocate virgin memory (mapped but unpopulated)
    size_t size = 1024 * 1024; // 1 MB
    void *buf = mmap(NULL, size, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    if (buf == MAP_FAILED) {
        perror("mmap");
        return 1;
    }
    
    // recv into the virgin buffer will trigger page faults
    ssize_t n = recv(client, buf, size, 0);
    if (n < 0) perror("recv");
    
    close(client);
    close(sock);
    return 0;
}
CEOF

gcc "$C_SRC" -o "$C_BIN"

# ── Step 2: Start listener ────────────────────────────────────────────────
echo "[1/4] Starting virgin memory listener..."
"$C_BIN" > /tmp/phase4_pid.txt &
C_PID=$!
sleep 0.5
LISTENER_PID=$(cat /tmp/phase4_pid.txt)
echo "    Listener PID: $LISTENER_PID"

# ── Step 3: Start tcpje ───────────────────────────────────────────────────
echo "[2/4] Starting tcpje (phase 4)..."
> "$OUTPUT_FILE"
sudo "$BINARY" --phase 4 --pid "$LISTENER_PID" >> "$OUTPUT_FILE" 2>&1 &
TOOL_PID=$!
sleep 3

# ── Step 4: Send payload to trigger page faults ───────────────────────────
echo "[3/4] Sending data to trigger page faults..."
dd if=/dev/zero bs=1024 count=1024 2>/dev/null | nc 127.0.0.1 9090 || true

# Wait for events
echo "    Waiting up to ${TIMEOUT}s for events..."
ELAPSED=0
while [ $ELAPSED -lt $TIMEOUT ]; do
    if grep -q '"page_faults":[1-9]' "$OUTPUT_FILE" 2>/dev/null; then
        break
    fi
    sleep 1
    ELAPSED=$((ELAPSED + 1))
done

# ── Step 5: Validate output ───────────────────────────────────────────────
echo "[4/4] Validating events..."
PASS=true

if grep -q '"page_faults":[1-9]' "$OUTPUT_FILE" 2>/dev/null; then
    echo "    ✅  Page faults detected > 0!"
else
    echo "    ❌  No page faults detected!"
    PASS=false
fi

if grep -q '"acceptq_depth"' "$OUTPUT_FILE" 2>/dev/null; then
    echo "    ✅  acceptq_depth recorded!"
else
    echo "    ❌  acceptq_depth NOT found!"
    PASS=false
fi

# ── Cleanup ───────────────────────────────────────────────────────────────
rm -f "$C_SRC" "$C_BIN" /tmp/phase4_pid.txt
kill "$LISTENER_PID" 2>/dev/null || true
sudo pkill -f "$BINARY" 2>/dev/null || true
sleep 0.5

echo ""
if [ "$PASS" = true ]; then
    echo "✅  Phase 4 PASSED"
    exit 0
else
    echo "❌  Phase 4 FAILED — see $OUTPUT_FILE for raw output"
    cat "$OUTPUT_FILE"
    exit 1
fi
