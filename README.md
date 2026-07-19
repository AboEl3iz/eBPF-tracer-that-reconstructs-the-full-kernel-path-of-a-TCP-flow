# TCP Journey Explorer

![Go](https://img.shields.io/badge/Go-00ADD8?style=for-the-badge&logo=go&logoColor=white)
![eBPF](https://img.shields.io/badge/eBPF-2A2A2A?style=for-the-badge&logo=linux&logoColor=white)
![Linux](https://img.shields.io/badge/Linux-FCC624?style=for-the-badge&logo=linux&logoColor=black)
![C](https://img.shields.io/badge/C-00599C?style=for-the-badge&logo=c&logoColor=white)
![Bubble Tea](https://img.shields.io/badge/Bubble_Tea-FF0055?style=for-the-badge&logo=go&logoColor=white)

**A per-packet, per-connection eBPF tracer that reconstructs the full kernel path of a TCP flow: NIC → IRQ → SoftIRQ → netfilter/TCP stack → socket → scheduler wakeup → `recv()` return in userspace.**

TCP Journey Explorer provides a high-resolution, causal timeline of where time is spent during network processing, breaking down latency and cost for every hop.

---

##  Why this exists

`tcpdump` tells you *when* a packet crossed the wire. `ss -i` tells you the *current* socket state. Neither tells you **where the time went** between those two points. 

TCP Journey Explorer answers critical questions per packet or per connection:
1. **Latency per step:** NIC → IRQ → softirq (NAPI poll) → GRO → IP → TCP input → socket enqueue → scheduler wakeup → context switch in → syscall return.
2. **CPU work:** How much on-CPU time was spent in each kernel subsystem.
3. **Core migration:** Did the softirq run on a different core than the app that finally consumed the data?
4. **Scheduler behavior:** Was the receiving task already running, or did it block and get woken up? How long was the runqueue wait?
5. **Page faults:** Did the data copy trigger minor/major faults?
6. **Queue depths:** Accept queue and receive queue backlogs.

---

## 📸 Screenshots

![TUI Dashboard 1](./screenshots/dashboard_1.png)
<br/>
![TUI Dashboard 2](./screenshots/dashboard_2.png)

---

##  Architecture Overview

*   **Kernel Space (C):** Leverages eBPF (libbpf, CO-RE) hooking into tracepoints and kprobes across the IRQ, network stack, and scheduler subsystems.
*   **User Space (Go):** Uses `cilium/ebpf` to manage eBPF maps and consume the `BPF_MAP_TYPE_RINGBUF`. 
*   **UI:** A TUI built with `bubbletea` offering a causal swimlane view of individual packet journeys, alongside aggregate metrics.
*   **Correlation Engine:** Uses a two-phase correlation model:
    *   **SKB-Scope:** Correlates hardware interrupts to the network stack via `sk_buff` pointers.
    *   **Flow-Scope:** Hands off to 4-tuple flow tracking to stitch network stack processing to userspace scheduler wakeups.

---

##  Implementation Phases


*   **Phase 0 - Skeleton (The Wait Path):** Scheduler & syscall correlation.
*   **Phase 1 - TCP Input Path:** Flow-scope integration (`tcp_v4_rcv` to `sock_def_readable`).
*   **Phase 2 - IRQ / SoftIRQ:** Packet-scope to flow-scope handoff (hardware layer).
*   **Phase 3 - Core Migration:** CPU accounting and cross-core penalty tracking.
*   **Phase 4 - Queues & Page Faults:** Deep memory management metrics.
*   **Phase 5 - Production Hardening:** Sampling, filtering, and the comprehensive TUI.

---

## Prerequisites (Target)

*   **OS:** Linux Kernel 5.10+ (Requires BTF support `CONFIG_DEBUG_INFO_BTF=y`)
*   **Compiler:** Clang/LLVM (for compiling eBPF programs)
*   **Toolchain:** Go 1.21+

---


##  Recent Updates

### Phase 1 Updates (TCP Input Path)
* **Shifted to `tcp_rcv_established`**: Replaced the early `tcp_v4_rcv` hook with `tcp_rcv_established` to guarantee the socket pointer is fully valid before attempting to map packets. This reliably captures incoming external network traffic.
* **Lock-Free IRQ Correlation**: Deprecated the volatile `napi_gro_receive` skb-tracking logic. Instead, the probe directly reads from per-CPU timestamp maps inside the `NET_RX_SOFTIRQ` context, ensuring perfectly synchronized hardware IRQ latencies without race conditions.
* **Retroactive Flow Filtering**: Enhanced the TUI to dynamically scan its memory and retroactively display intermediate background kernel events (like `TCP_V4_RCV` and `DATA_QUEUED`) natively in the event list when filtering by a specific application PID.

### Phase 2: Hardware IRQ / SoftIRQ Deep Dive
**Lock-Free IRQ Correlation (The Timer Overwrite Race Condition)**
Capturing the exact moment a physical Network Interface Card (NIC) interrupts the CPU is notoriously difficult. Our original design used `napi_gro_receive` and an `skb` tracker, but it was highly volatile. We then tried using `irq_handler_entry`, but because the subsequent software processing (`NET_RX_SOFTIRQ`) takes a relatively long time, completely unrelated hardware interrupts (like CPU Timers) would often fire on the same CPU core, actively overwriting our network IRQ timestamp in the eBPF map!
To definitively fix this, we implemented a **lock-free snapshotting mechanism**. The exact microsecond the `softirq_entry` fires to process network packets, our eBPF program reads the raw IRQ timestamp and copies it into a frozen, protected map (`net_irq_ts`). When `tcp_rcv_established` runs later in that same CPU context, it reads the frozen timestamp, ensuring perfectly synchronized hardware IRQ latencies that are utterly immune to timer overwrites.

### Phase 3: Core Migration & CPU Accounting
* **Thread Migration Tracking**: Added a kernel tracepoint on `sched_migrate_task` to detect if the Linux scheduler moves the socket's owning task to a different CPU runqueue while it is runnable.
* **Migration Penalty Warnings**: Created a dedicated Go analysis module (`internal/analysis/migration.go`) that analyzes every packet's journey in real-time. It actively flags a `MIGRATION PENALTY` if it detects that the CPU core which woke the task up (`wake_cpu`) differs from the CPU core where the task actually executed the syscall (`oncpu_cpu`), or if the `migrated` flag was explicitly set by the kernel.
* **Automated Cross-Core Testing**: Built a rigorous test harness (`tests/phase3_test.sh`) utilizing `taskset` to explicitly pin the Node.js listener and the client sender to completely different CPU cores, intentionally forcing cross-core penalties to verify the latency accounting engine.

### Phase 4: Queues & Page Faults
* **Accept Queue Depth**: Added a kprobe on `inet_csk_accept` to directly read the listener socket's `sk_ack_backlog`. This exposes exactly how deep the pending connection queue was the moment the server accepted the new socket.
* **Page Fault Tracking**: Inserted a kprobe on the kernel's `handle_mm_fault` function. This actively increments a counter whenever the application triggers a page fault while blocked in a syscall, exposing the hidden latency cost of the kernel mapping fresh memory pages during network data copies.
* **Payload Byte Tracking**: Hooked into `skb_copy_datagram_iter` to accurately track the exact number of payload bytes being copied from the kernel into userspace buffers.
* **Automated Memory Testing**: Wrote a custom C client inside the test harness (`tests/phase4_test.sh`) that uses `mmap(..., MAP_ANONYMOUS | MAP_PRIVATE)` to allocate "virgin" memory buffers. Receiving TCP data into these unpopulated buffers guarantees `handle_mm_fault` will fire in the kernel, successfully validating the page fault accounting logic.

### Phase 5 & 6: TUI UX & Visualizations
* **Interactive Event Modal**: Built a rich interactive UI allowing users to press `Enter` on any packet event to open a modal that dynamically renders a complete chronological latency hierarchy (from hardware IRQ up to the userspace syscall).
* **Universal Application Support**: Replaced explicit syscall tracing with native `tcp_recvmsg` kprobes. This guarantees the tracer works flawlessly with *any* application (Node.js, Go, Python, cURL) regardless of whether they use `epoll`, `read`, `recvfrom`, or `recvmsg`!
* **Dynamic Data Visualizations**: Implemented a responsive Latency Pie Chart to break down the proportional cost of processing (IRQ vs TCP vs Sched vs Syscall) for the most recent journey, alongside a multi-axis Scatter Plot tracking both the kernel's Wait Queue and the Socket Accept Queue depth.
* **Retroactive Flow Filtering**: Because intermediate kernel steps (like `TCP_V4_RCV`) are executed by background kernel threads (`PID 0`), filtering the TUI by an application's PID normally hides them. We implemented a rolling memory buffer that detects when an application consumes a socket, allowing the TUI to retroactively scan its memory and "unhide" all prior background kernel events associated with that specific packet flow.

---

## 🏃 Quick Start

To instantly compile and run the full TUI dashboard, run the following commands in your terminal:

```bash
# Generate eBPF bindings and compile the Go userspace application
make generate && make build

# Launch the interactive TUI Dashboard (requires sudo for eBPF attachments)
make run-tui
```
