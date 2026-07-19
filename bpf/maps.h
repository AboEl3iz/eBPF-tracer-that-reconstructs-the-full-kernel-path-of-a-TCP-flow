// SPDX-License-Identifier: GPL-2.0
/*
 * maps.h — BPF map declarations shared across all .bpf.c translation units.
 *
 * Map definitions use the standard BTF-annotated style so bpf2go can pick
 * up map types automatically.  All types come from vmlinux.h via common.h.
 */
#ifndef __MAPS_H
#define __MAPS_H

#include <bpf/bpf_helpers.h>
#include "common.h"

/*
 * Phase-0/1: flow-scope state — keyed by 4-tuple hash or sk pointer.
 * LRU so it degrades gracefully under high connection rates.
 */
struct {
    __uint(type, BPF_MAP_TYPE_LRU_HASH);
    __uint(max_entries, 65536);
    __type(key,   __u64);
    __type(value, struct journey_event);
} flow_journeys SEC(".maps");

/*
 * Phase-2: skb-scope state — keyed by sk_buff pointer.
 * Very high churn; LRU keeps it bounded automatically.
 */
struct {
    __uint(type, BPF_MAP_TYPE_LRU_HASH);
    __uint(max_entries, 65536);
    __type(key,   __u64);
    __type(value, struct journey_event);
} skb_journeys SEC(".maps");

/*
 * Phase-0/1: pid → waking flow key — lets sched_wakeup correlate back.
 */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 4096);
    __type(key,   __u32);   /* pid */
    __type(value, __u64);   /* flow_key */
} wake_target SEC(".maps");

/*
 * Phase-0: Per-pid in-flight journey — populated at sys_enter, finalised at sys_exit.
 * Shared with Phase-4 to track page faults during the syscall.
 */
struct {
    __uint(type, BPF_MAP_TYPE_HASH);
    __uint(max_entries, 4096);
    __type(key,   __u32);
    __type(value, struct journey_event);
} inflight SEC(".maps");

/*
 * Ring buffer used by all phases to push complete/partial events to userspace.
 * 16 MB — adjust via --ringbuf-size CLI flag in Go.
 */
struct {
    __uint(type, BPF_MAP_TYPE_RINGBUF);
    __uint(max_entries, 1 << 24); /* 16 MB */
} events SEC(".maps");

/*
 * Phase-2: Per-CPU scratch for SoftIRQ/IRQ start timestamps.
 * Used by tcp_rcv_established to fetch IRQ metrics lock-free.
 */
struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, 1);
    __type(key,   __u32);
    __type(value, __u64);
} softirq_start_ts SEC(".maps");

struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, 1);
    __type(key,   __u32);
    __type(value, __u64);
} irq_start_ts SEC(".maps");

struct {
    __uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
    __uint(max_entries, 1);
    __type(key,   __u32);
    __type(value, __u64);
} net_irq_ts SEC(".maps");

#endif /* __MAPS_H */
