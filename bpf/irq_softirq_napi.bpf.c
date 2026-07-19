// SPDX-License-Identifier: GPL-2.0
/*
 * irq_softirq_napi.bpf.c — Phase 2
 *
 * Probes:
 *   tracepoint/irq/irq_handler_entry   → hardware IRQ fires for NIC queue (T0)
 *   tracepoint/irq/irq_handler_exit    → IRQ handler returns
 *   tracepoint/irq/softirq_entry       → NET_RX_SOFTIRQ begins (T1)
 *   tracepoint/irq/softirq_exit        → NET_RX_SOFTIRQ ends
 *   kprobe/napi_gro_receive (return)   → skb passed up or merged by GRO
 *
 * The skb-scope key is born here.  At napi_gro_receive exit we create a
 * journey_event keyed by (u64)skb and store it in skb_journeys.  tcp_v4_rcv
 * (Phase 1) picks it up, copies timestamps into the flow-scope journey, and
 * deletes the skb entry — completing the hand-off.
 *
 * NET_RX_SOFTIRQ vector number is 3 on all architectures in mainline Linux.
 */

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include <bpf/bpf_core_read.h>
#include "common.h"
#include "maps.h"

#define NET_RX_SOFTIRQ 3

/* Maps softirq_start_ts and irq_start_ts are now in maps.h */

/* ========================================================= IRQ tracepoints */

SEC("tracepoint/irq/irq_handler_entry")
int tp_irq_entry(struct trace_event_raw_irq_handler_entry *ctx)
{
    __u32 key = 0;
    __u64 now = bpf_ktime_get_ns();
    bpf_map_update_elem(&irq_start_ts, &key, &now, BPF_ANY);
    return 0;
}

SEC("tracepoint/irq/irq_handler_exit")
int tp_irq_exit(struct trace_event_raw_irq_handler_exit *ctx)
{
    /* Nothing to do here for Phase 2; timestamp already captured at entry. */
    return 0;
}

/* ===================================================== SoftIRQ tracepoints */

SEC("tracepoint/irq/softirq_entry")
int tp_softirq_entry(struct trace_event_raw_softirq *ctx)
{
    /* Only care about NET_RX softirq. */
    if (ctx->vec != NET_RX_SOFTIRQ)
        return 0;

    __u32 key = 0;
    __u64 now = bpf_ktime_get_ns();
    bpf_map_update_elem(&softirq_start_ts, &key, &now, BPF_ANY);

    /* Freeze the IRQ timestamp for this SoftIRQ run to protect against
     * other non-network IRQs (like timers) overwriting it. */
    __u64 *raw_irq = bpf_map_lookup_elem(&irq_start_ts, &key);
    if (raw_irq) {
        bpf_map_update_elem(&net_irq_ts, &key, raw_irq, BPF_ANY);
    }

    return 0;
}

SEC("tracepoint/irq/softirq_exit")
int tp_softirq_exit(struct trace_event_raw_softirq *ctx)
{
    if (ctx->vec != NET_RX_SOFTIRQ)
        return 0;
    /* Could measure duration here; left as future work. */
    return 0;
}

/* Removed napi_gro_receive - IRQ timestamps now fetched lock-free in tcp_rcv_established */

char LICENSE[] SEC("license") = "GPL";
