package domain

import "time"

// PowerMonitor is the power-outage rule for one node: an alert opens as
// soon as the node reports mains lost and resolves when it reports mains
// back. The node already debounces, so there is no threshold. Reports are
// ordered by the node's ts; an older report than the last one is ignored,
// so a replayed "started" never reopens an outage that has ended.
type PowerMonitor struct {
	lastTS time.Time
}

// ObserveOutage returns the decision for one outage report.
func (m *PowerMonitor) ObserveOutage(started bool, startedAt, ts time.Time) Decision {
	if ts.Before(m.lastTS) {
		return Decision{}
	}
	m.lastTS = ts
	if started {
		return Decision{Transition: Open, Since: startedAt}
	}
	return Decision{Transition: Resolve}
}
