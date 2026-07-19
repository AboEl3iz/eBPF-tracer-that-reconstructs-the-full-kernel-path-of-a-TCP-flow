// SPDX-License-Identifier: GPL-2.0
/*
 * sched_syscalls.bpf.c — Phase 0
 *
 * Probes:
 *   tracepoint/sched/sched_wakeup         → record t_sched_wakeup
 *   tracepoint/sched/sched_switch         → record t_sched_oncpu, rq_wait_ns
 *   kprobe/tcp_recvmsg                     → record t_syscall_enter
 *   kretprobe/tcp_recvmsg                  → record t_syscall_return, emit event
 *
 * Correlation key at this phase: pid.
 * A per-pid scratch map stores the partial journey while the tcp read
 * is in flight; kretprobe finalises and emits it.
 */

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include <bpf/bpf_core_read.h>
#include "common.h"
#include "maps.h"


/* ------------------------------------------------------------------ helpers */
static __always_inline void emit(struct journey_event *je) {
    struct journey_event *slot =
        bpf_ringbuf_reserve(&events, sizeof(*je), 0);
    if (!slot)
        return;
    *slot = *je;
    bpf_ringbuf_submit(slot, 0);
}

/* ------------------------------------------------------- sched_wakeup */
/*
 * vmlinux.h exposes sched_wakeup via struct trace_event_raw_sched_wakeup_template
 * (the template is shared by sched_wakeup / sched_wakeup_new).
 */
SEC("tracepoint/sched/sched_wakeup")
int tp_sched_wakeup(struct trace_event_raw_sched_wakeup_template *ctx)
{
    __u32 tgt_pid = BPF_CORE_READ(ctx, pid);
    struct journey_event *je = bpf_map_lookup_elem(&inflight, &tgt_pid);
    if (!je)
        return 0;

    je->t_sched_wakeup = bpf_ktime_get_ns();
    je->wake_cpu       = BPF_CORE_READ(ctx, target_cpu);
    return 0;
}

/* ------------------------------------------------------- sched_switch */
SEC("tracepoint/sched/sched_switch")
int tp_sched_switch(struct trace_event_raw_sched_switch *ctx)
{
    __u32 next_pid = BPF_CORE_READ(ctx, next_pid);
    struct journey_event *je = bpf_map_lookup_elem(&inflight, &next_pid);
    if (!je || je->t_sched_wakeup == 0)
        return 0;

    __u64 now         = bpf_ktime_get_ns();
    je->t_sched_oncpu = now;
    je->oncpu_cpu     = bpf_get_smp_processor_id();
    je->migrated      = (je->wake_cpu != je->oncpu_cpu) ? 1 : 0;
    je->rq_wait_ns    = now - je->t_sched_wakeup;
    return 0;
}

/* -------------------------------------------------- sched_migrate_task */
SEC("tracepoint/sched/sched_migrate_task")
int tp_sched_migrate_task(struct trace_event_raw_sched_migrate_task *ctx)
{
    __u32 pid = BPF_CORE_READ(ctx, pid);
    struct journey_event *je = bpf_map_lookup_elem(&inflight, &pid);
    if (!je)
        return 0;

    /* Task has been moved to a different runqueue while runnable. */
    je->migrated = 1;
    return 0;
}

/* ------------------------------------------- tcp_recvmsg (enter) */
SEC("kprobe/tcp_recvmsg")
int BPF_KPROBE(kprobe_tcp_recvmsg, struct sock *sk)
{
    __u64 id  = bpf_get_current_pid_tgid();
    __u32 pid = (__u32)(id >> 32);
    __u32 tid = (__u32)(id);

    struct journey_event je = {};
    __u64 flow_key = (__u64)(unsigned long)sk;
    
    struct journey_event *flow_je = bpf_map_lookup_elem(&flow_journeys, &flow_key);
    if (flow_je) {
        je = *flow_je;
    }

    je.flow_key        = flow_key;
    je.t_syscall_enter = bpf_ktime_get_ns();
    je.pid             = pid;
    je.tid             = tid;
    je.event_type      = EVT_SYSCALL_ENTER;

    bpf_map_update_elem(&inflight, &pid, &je, BPF_ANY);
    return 0;
}

/* -------------------------------------------- tcp_recvmsg (exit) */
SEC("kretprobe/tcp_recvmsg")
int BPF_KRETPROBE(kretprobe_tcp_recvmsg, int ret)
{
    __u64 id  = bpf_get_current_pid_tgid();
    __u32 pid = (__u32)(id >> 32);

    struct journey_event *je = bpf_map_lookup_elem(&inflight, &pid);
    if (!je)
        return 0;

    if (ret <= 0) {
        bpf_map_delete_elem(&inflight, &pid);
        return 0;
    }

    je->t_syscall_return = bpf_ktime_get_ns();
    je->bytes            = (__u32)ret;
    je->event_type       = EVT_SYSCALL_EXIT;

    /* Precompute rq_wait if sched hooks fired. */
    if (je->t_sched_oncpu > je->t_sched_wakeup && je->rq_wait_ns == 0)
        je->rq_wait_ns = je->t_sched_oncpu - je->t_sched_wakeup;

    emit(je);
    
    /* Clean up maps */
    __u64 flow_key = je->flow_key;
    bpf_map_delete_elem(&flow_journeys, &flow_key);
    bpf_map_delete_elem(&inflight, &pid);
    return 0;
}

char LICENSE[] SEC("license") = "GPL";
