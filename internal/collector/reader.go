package collector

import (
	"encoding/binary"
	"fmt"
	"log"

	"github.com/cilium/ebpf/ringbuf"
)

// JourneyEvent mirrors the C struct journey_event — must match byte-for-byte.
type JourneyEvent struct {
	FlowKey        uint64
	Saddr          uint32
	Daddr          uint32
	Sport          uint16
	Dport          uint16
	EventType      uint8
	Migrated       uint8
	_              [2]uint8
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
}

// Reader reads journey_event records from the kernel ring buffer.
type Reader struct {
	rd     *ringbuf.Reader
	Events chan JourneyEvent
}

// NewReader creates a ring-buffer reader backed by the given map.
func NewReader(rd *ringbuf.Reader) *Reader {
	return &Reader{
		rd:     rd,
		Events: make(chan JourneyEvent, 256),
	}
}

// Run consumes records until the ring buffer is closed or an error occurs.
// Call this in a goroutine.
func (r *Reader) Run() {
	defer close(r.Events)
	for {
		record, err := r.rd.Read()
		if err != nil {
			if err == ringbuf.ErrClosed {
				return
			}
			log.Printf("ringbuf read error: %v", err)
			continue
		}
		evt, err := parseRecord(record.RawSample)
		if err != nil {
			log.Printf("parse error: %v", err)
			continue
		}
		r.Events <- evt
	}
}

func parseRecord(data []byte) (JourneyEvent, error) {
	const minSize = 128
	if len(data) < minSize {
		return JourneyEvent{}, fmt.Errorf("short record: %d bytes", len(data))
	}
	le := binary.LittleEndian
	var e JourneyEvent
	e.FlowKey        = le.Uint64(data[0:])
	e.Saddr          = le.Uint32(data[8:])
	e.Daddr          = le.Uint32(data[12:])
	e.Sport          = le.Uint16(data[16:])
	e.Dport          = le.Uint16(data[18:])
	e.EventType      = data[20]
	e.Migrated       = data[21]
	// 2 bytes padding at [22:24]
	e.WakeCPU        = le.Uint32(data[24:])
	e.OncpuCPU       = le.Uint32(data[28:])
	e.PID            = le.Uint32(data[32:])
	e.TID            = le.Uint32(data[36:])
	e.TIrq           = le.Uint64(data[40:])
	e.TSoftirqEntry  = le.Uint64(data[48:])
	e.TNapiGro       = le.Uint64(data[56:])
	e.TTcpInput      = le.Uint64(data[64:])
	e.TDataQueued    = le.Uint64(data[72:])
	e.TWakeIssued    = le.Uint64(data[80:])
	e.TSchedWakeup   = le.Uint64(data[88:])
	e.TSchedOncpu    = le.Uint64(data[96:])
	e.TSyscallEnter  = le.Uint64(data[104:])
	e.TSyscallReturn = le.Uint64(data[112:])
	e.RqWaitNs       = le.Uint64(data[120:])
	e.PageFaults     = le.Uint32(data[128:])
	e.Bytes          = le.Uint32(data[132:])
	return e, nil
}
