// SPDX-License-Identifier: GPL-2.0
/*
 * memory.bpf.c — Phase 4
 *
 * Probes:
 *   kprobe/inet_csk_accept: Record accept queue depth
 *   kprobe/handle_mm_fault: Track page faults for the current PID
 *   kprobe/skb_copy_datagram_iter: Track memory copies from SKB to user
 */

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include <bpf/bpf_core_read.h>
#include "common.h"
#include "maps.h"

#define EVT_ACCEPTQ 11

/* ------------------------------------------------------------------ helpers */
static __always_inline void emit(struct journey_event *je) {
    struct journey_event *slot =
        bpf_ringbuf_reserve(&events, sizeof(*je), 0);
    if (!slot)
        return;
    *slot = *je;
    bpf_ringbuf_submit(slot, 0);
}

/* ------------------------------------------------------- inet_csk_accept */
SEC("kprobe/inet_csk_accept")
int BPF_KPROBE(kprobe_inet_csk_accept, struct sock *sk)
{
    __u32 backlog = BPF_CORE_READ(sk, sk_ack_backlog);
    
    struct journey_event je = {};
    je.event_type = EVT_ACCEPTQ;
    je.acceptq_depth = backlog;
    je.pid = (__u32)(bpf_get_current_pid_tgid() >> 32);
    je.tid = (__u32)(bpf_get_current_pid_tgid());
    
    emit(&je);
    return 0;
}

/* ------------------------------------------------------- handle_mm_fault */
SEC("kprobe/handle_mm_fault")
int BPF_KPROBE(kprobe_handle_mm_fault)
{
    __u32 pid = (__u32)(bpf_get_current_pid_tgid() >> 32);
    struct journey_event *je = bpf_map_lookup_elem(&inflight, &pid);
    if (!je)
        return 0;

    /* A page fault occurred while this PID is inside a syscall (like recvfrom). */
    je->page_faults++;
    return 0;
}

/* ------------------------------------------------ skb_copy_datagram_iter */
SEC("kprobe/skb_copy_datagram_iter")
int BPF_KPROBE(kprobe_skb_copy_datagram_iter, struct sk_buff *skb, int offset, void *to, int len)
{
    __u32 pid = (__u32)(bpf_get_current_pid_tgid() >> 32);
    struct journey_event *je = bpf_map_lookup_elem(&inflight, &pid);
    if (!je)
        return 0;

    if (len > 0) {
        je->bytes += (__u32)len;
    }
    return 0;
}

char LICENSE[] SEC("license") = "GPL";
