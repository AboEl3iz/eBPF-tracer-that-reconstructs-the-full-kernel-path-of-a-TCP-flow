package analysis

import (
	"fmt"

	"github.com/karim/tcpje/internal/types"
)

// MigrationPenalty represents a cross-core migration incident.
type MigrationPenalty struct {
	PID       uint32
	FlowKey   uint64
	WakeCPU   uint32
	OncpuCPU  uint32
	RqWaitNs  uint64
}

// CheckMigration analyzes a journey event and returns a penalty report if a migration occurred.
// Returns nil if the task was scheduled on the same CPU it was woken up on.
func CheckMigration(evt *types.JourneyEvent) *MigrationPenalty {
	// Either dynamic migration (sched_migrate_task) occurred or it simply ran on a different CPU
	if evt.Migrated == 1 || (evt.WakeCPU != evt.OncpuCPU && evt.TSchedWakeup > 0 && evt.TSchedOncpu > 0) {
		return &MigrationPenalty{
			PID:      evt.PID,
			FlowKey:  evt.FlowKey,
			WakeCPU:  evt.WakeCPU,
			OncpuCPU: evt.OncpuCPU,
			RqWaitNs: evt.RqWaitNs,
		}
	}
	return nil
}

func (m *MigrationPenalty) String() string {
	return fmt.Sprintf("[MIGRATION PENALTY] PID %d (Flow 0x%x) woken on CPU %d but executed on CPU %d (Wait: %d ns)",
		m.PID, m.FlowKey, m.WakeCPU, m.OncpuCPU, m.RqWaitNs)
}
