package types

// JourneyEvent mirrors the C struct journey_event — field layout must match
// common.h exactly, including the 2-byte implicit padding after Migrated.
type JourneyEvent struct {
	FlowKey        uint64
	Saddr          uint32
	Daddr          uint32
	Sport          uint16
	Dport          uint16
	EventType      uint8
	Migrated       uint8
	_              [2]uint8 // padding: C inserts 2 bytes here for __u32 alignment
	WakeCPU        uint32
	OncpuCPU       uint32
	PID            uint32
	TID            uint32
	TIrq           uint64
	TSoftirqEntry  uint64
	TNapiGro       uint64
	TTcpInput      uint64
	TDataQueued    uint64
	TWakeIssued    uint64
	TSchedWakeup   uint64
	TSchedOncpu    uint64
	TSyscallEnter  uint64
	TSyscallReturn uint64
	RqWaitNs       uint64
	PageFaults     uint32
	Bytes          uint32
	AcceptqDepth   uint32
}
