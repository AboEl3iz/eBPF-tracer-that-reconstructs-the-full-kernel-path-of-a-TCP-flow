// SPDX-License-Identifier: GPL-2.0
#ifndef __COMMON_H
#define __COMMON_H

/*
 * vmlinux.h provides all kernel types via BTF (CO-RE).
 * Do NOT include <linux/types.h> — it requires host asm headers
 * which are not available when cross-compiling for the BPF target.
 */
#include "vmlinux.h"

/* Event type constants */
#define EVT_SCHED_WAKEUP     1
#define EVT_SCHED_ONCPU      2
#define EVT_SYSCALL_ENTER    3
#define EVT_SYSCALL_EXIT     4
#define EVT_TCP_V4_RCV       5
#define EVT_DATA_QUEUED      6
#define EVT_SOCK_READABLE    7
#define EVT_IRQ_ENTRY        8
#define EVT_SOFTIRQ_ENTRY    9
#define EVT_NAPI_GRO         10

/* Shared per-packet/per-flow journey event — must match Go-side struct exactly. */
struct journey_event {
    __u64 flow_key;          /* hash of 4-tuple or sk pointer        */
    __u32 saddr, daddr;      /* network byte order                   */
    __u16 sport, dport;
    __u8  event_type;        /* EVT_* constants above                */
    __u8  migrated;          /* 1 if task migrated between wake/run  */
    __u32 wake_cpu;
    __u32 oncpu_cpu;
    __u32 pid;
    __u32 tid;

    __u64 t_irq;             /* 0 if not observed (virtio path)      */
    __u64 t_softirq_entry;
    __u64 t_napi_gro;
    __u64 t_tcp_input;
    __u64 t_data_queued;
    __u64 t_wake_issued;
    __u64 t_sched_wakeup;
    __u64 t_sched_oncpu;
    __u64 t_syscall_enter;
    __u64 t_syscall_return;

    __u64 rq_wait_ns;       /* Time spent on runqueue */

    __u32 page_faults;      /* Number of page faults hit during copy */
    __u32 bytes;            /* Bytes processed */
    __u32 acceptq_depth;    /* Accept queue depth */
};

#endif /* __COMMON_H */
