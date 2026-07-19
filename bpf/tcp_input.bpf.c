// SPDX-License-Identifier: GPL-2.0
/*
 * tcp_input.bpf.c — Phase 1
 *
 * Probes:
 *   kprobe/tcp_rcv_established → enter TCP established rx; stamp t_tcp_input & IRQ times
 *   kprobe/tcp_data_queue  → data landed in socket rx queue; stamp t_data_queued
 *   kprobe/sock_def_readable → wakeup issued; stamp t_wake_issued
 *   kprobe/sk_wait_data    → reader is going to sleep; record pid→flow_key
 *
 * Correlation key: flow_key = (u64)sk
 * Uniqueness — avoids hash collisions on the loopback path.
 */

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include <bpf/bpf_core_read.h>
#include <bpf/bpf_endian.h>
#include "common.h"
#include "maps.h"

/* ------------------------------------------------------------------ helpers */

static __always_inline __u64 sk_to_key(struct sock *sk)
{
    return (__u64)(unsigned long)sk;
}

static __always_inline void emit(struct journey_event *je) {
    struct journey_event *slot =
        bpf_ringbuf_reserve(&events, sizeof(*je), 0);
    if (!slot)
        return;
    *slot = *je;
    bpf_ringbuf_submit(slot, 0);
}

/* ---------------------------------------------------------- tcp_rcv_established entry */
/*
 * At tcp_rcv_established the skb has been demuxed to a fully established socket (sk).
 * We open (or update) a flow-scope journey keyed by the sk pointer.
 */
SEC("kprobe/tcp_rcv_established")
int BPF_KPROBE(kprobe_tcp_rcv_established, struct sock *sk, struct sk_buff *skb)
{
    if (!sk)
        return 0;

    __u64 flow_key = sk_to_key(sk);
    __u64 now      = bpf_ktime_get_ns();

    struct journey_event je = {};
    je.flow_key    = flow_key;
    je.event_type  = EVT_TCP_V4_RCV;
    je.t_tcp_input = now;

    /* Read 4-tuple: src from inet_sock, dst from sock.__sk_common. */
    struct inet_sock *inet = (struct inet_sock *)sk;
    je.saddr = BPF_CORE_READ(inet, inet_saddr);
    je.daddr = BPF_CORE_READ(sk, __sk_common.skc_daddr);
    je.sport = BPF_CORE_READ(inet, inet_sport);
    je.dport = BPF_CORE_READ(sk, __sk_common.skc_dport);

    /* Fetch IRQ timestamps from the current CPU's SoftIRQ context! */
    __u32 cpu_key = 0;
    __u64 *irq_ts = bpf_map_lookup_elem(&net_irq_ts, &cpu_key);
    __u64 *softirq_ts = bpf_map_lookup_elem(&softirq_start_ts, &cpu_key);
    if (irq_ts) je.t_irq = *irq_ts;
    if (softirq_ts) je.t_softirq_entry = *softirq_ts;

    /* Insert or update flow journey — BPF_NOEXIST preserves any existing
     * timestamps from earlier in the journey (e.g. IRQ from Phase 2). */
    struct journey_event *existing =
        bpf_map_lookup_elem(&flow_journeys, &flow_key);
    if (existing) {
        existing->t_tcp_input = now;
        existing->event_type  = EVT_TCP_V4_RCV;
        if (irq_ts) existing->t_irq = *irq_ts;
        if (softirq_ts) existing->t_softirq_entry = *softirq_ts;
        emit(existing);
    } else {
        bpf_map_update_elem(&flow_journeys, &flow_key, &je, BPF_NOEXIST);
        emit(&je);
    }
    return 0;
}

/* ------------------------------------------------------- tcp_data_queue entry */
SEC("kprobe/tcp_data_queue")
int BPF_KPROBE(kprobe_tcp_data_queue, struct sock *sk, struct sk_buff *skb)
{
    if (!sk)
        return 0;

    __u64 flow_key = sk_to_key(sk);
    struct journey_event *je =
        bpf_map_lookup_elem(&flow_journeys, &flow_key);
    if (!je)
        return 0;

    je->t_data_queued = bpf_ktime_get_ns();
    je->event_type    = EVT_DATA_QUEUED;
    emit(je);
    return 0;
}

/* ---------------------------------------------------- sock_def_readable entry */
SEC("kprobe/sock_def_readable")
int BPF_KPROBE(kprobe_sock_def_readable, struct sock *sk)
{
    if (!sk)
        return 0;

    __u64 flow_key = sk_to_key(sk);
    struct journey_event *je =
        bpf_map_lookup_elem(&flow_journeys, &flow_key);
    if (!je)
        return 0;

    je->t_wake_issued = bpf_ktime_get_ns();
    je->event_type    = EVT_SOCK_READABLE;

    /* Emit a partial event so userspace can see each phase even before
     * the full journey completes at sys_exit_recvfrom. */
    emit(je);
    return 0;
}

/* ------------------------------------------------------- sk_wait_data entry */
/*
 * The reader is blocking — record pid→flow_key so sched_wakeup
 * can correlate back to the flow when the scheduler wakes this task.
 */
SEC("kprobe/sk_wait_data")
int BPF_KPROBE(kprobe_sk_wait_data, struct sock *sk)
{
    if (!sk)
        return 0;

    __u64 flow_key = sk_to_key(sk);
    __u32 pid      = (__u32)(bpf_get_current_pid_tgid() >> 32);
    bpf_map_update_elem(&wake_target, &pid, &flow_key, BPF_ANY);
    return 0;
}

char LICENSE[] SEC("license") = "GPL";
