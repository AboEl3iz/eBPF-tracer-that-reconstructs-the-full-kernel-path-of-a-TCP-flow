package collector

import (
	"sync"
	"time"
)

// Correlator manages in-flight journeys and evicts stale entries.
// It is the Go-side counterpart to the BPF flow_journeys / skb_journeys maps.
// In Phase 0–2 the kernel does most of the heavy lifting; this is a TTL
// reaper so we don't leak state if a flow never completes a recv() call.
type Correlator struct {
	mu       sync.Mutex
	journeys map[uint64]*FlowJourney // key = flow_key
	ttl      time.Duration
}

// FlowJourney holds accumulated events for one TCP flow.
type FlowJourney struct {
	Key      uint64
	Events   []JourneyEvent
	LastSeen time.Time
}

// NewCorrelator creates a correlator with the given TTL for stale journeys.
func NewCorrelator(ttl time.Duration) *Correlator {
	c := &Correlator{
		journeys: make(map[uint64]*FlowJourney),
		ttl:      ttl,
	}
	go c.reapLoop()
	return c
}

// Ingest adds an event to the appropriate flow journal.
func (c *Correlator) Ingest(evt JourneyEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()

	fj, ok := c.journeys[evt.FlowKey]
	if !ok {
		fj = &FlowJourney{Key: evt.FlowKey}
		c.journeys[evt.FlowKey] = fj
	}
	fj.Events = append(fj.Events, evt)
	fj.LastSeen = time.Now()
}

// reapLoop periodically removes journeys that have not received an event
// within the configured TTL (prevents unbounded memory growth).
func (c *Correlator) reapLoop() {
	ticker := time.NewTicker(c.ttl / 2)
	defer ticker.Stop()
	for range ticker.C {
		c.mu.Lock()
		deadline := time.Now().Add(-c.ttl)
		for k, fj := range c.journeys {
			if fj.LastSeen.Before(deadline) {
				delete(c.journeys, k)
			}
		}
		c.mu.Unlock()
	}
}
