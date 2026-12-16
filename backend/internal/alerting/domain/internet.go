package domain

import "time"

// MaxTargetsPerHub caps the check targets remembered per hub. Targets come
// from the agent's config (a handful), but the value is untrusted input, so
// the map must not grow without bound. The oldest result is evicted.
const MaxTargetsPerHub = 16

type checkResult struct {
	ok bool
	ts time.Time // producer clock: orders results only
}

// HubMonitor is the internet-down rule for one hub. Durations are measured
// on the backend clock (receive times, last-seen, now); the agent's ts only
// orders results, so a late replayed result never overwrites a newer one.
//
// It opens when, for longer than the threshold, either every check target's
// latest result failed (CauseChecksFailing) or nothing was heard from the
// hub (CauseHubSilent). Once open, it resolves as soon as the hub is heard
// again and at least one target's latest result is ok; there is no
// threshold on the way back, so recovery never bounces.
//
// Evaluate does not change state: the caller reports the outcome with
// Opened or Resolved after it has been stored.
type HubMonitor struct {
	threshold    time.Duration
	checks       map[string]checkResult // key: check + " " + target
	failingSince time.Time              // zero unless every target fails
	lastSeen     time.Time

	open     bool
	restored bool // open alert loaded at start: needs a fresh ok check to resolve
}

// NewHubMonitor builds a monitor with no observations and no open alert.
func NewHubMonitor(threshold time.Duration) *HubMonitor {
	return &HubMonitor{threshold: threshold, checks: map[string]checkResult{}}
}

// ObserveSeen moves the hub's last-seen time forward; it never goes back.
func (m *HubMonitor) ObserveSeen(at time.Time) {
	if at.After(m.lastSeen) {
		m.lastSeen = at
	}
}

// ObserveCheck records one ping or DNS result. ts is the agent's time,
// receivedAt the backend's. A result older (by ts) than the one already
// held for the same check and target is ignored.
func (m *HubMonitor) ObserveCheck(check, target string, ok bool, ts, receivedAt time.Time) {
	m.ObserveSeen(receivedAt)
	key := check + " " + target
	if prev, found := m.checks[key]; found && ts.Before(prev.ts) {
		return
	}
	if _, found := m.checks[key]; !found && len(m.checks) >= MaxTargetsPerHub {
		m.evictOldest()
	}
	m.checks[key] = checkResult{ok: ok, ts: ts}
	if ok {
		m.restored = false
	}
	switch {
	case !m.allFailing():
		m.failingSince = time.Time{}
	case m.failingSince.IsZero():
		m.failingSince = receivedAt
	}
}

func (m *HubMonitor) evictOldest() {
	var (
		oldestKey string
		oldest    time.Time
		first     = true
	)
	for k, r := range m.checks {
		if first || r.ts.Before(oldest) {
			oldestKey, oldest, first = k, r.ts, false
		}
	}
	delete(m.checks, oldestKey)
}

func (m *HubMonitor) allFailing() bool {
	if len(m.checks) == 0 {
		return false
	}
	for _, r := range m.checks {
		if r.ok {
			return false
		}
	}
	return true
}

// Evaluate decides, at backend time now, whether an alert opens or resolves.
func (m *HubMonitor) Evaluate(now time.Time) Decision {
	silent := !m.lastSeen.IsZero() && now.Sub(m.lastSeen) > m.threshold
	if !m.open {
		switch {
		case !m.failingSince.IsZero() && now.Sub(m.failingSince) > m.threshold:
			return Decision{Transition: Open, Cause: CauseChecksFailing, Since: m.failingSince}
		case silent:
			return Decision{Transition: Open, Cause: CauseHubSilent, Since: m.lastSeen}
		}
		return Decision{}
	}
	if m.lastSeen.IsZero() || silent || m.allFailing() || m.restored {
		return Decision{}
	}
	return Decision{Transition: Resolve}
}

// Opened records that an alert is now open.
func (m *HubMonitor) Opened() { m.open = true }

// Resolved records that the open alert is resolved.
func (m *HubMonitor) Resolved() { m.open, m.restored = false, false }

// Restore marks an alert that was already open when the backend started.
// The check history is gone, so it resolves only after a fresh ok check.
func (m *HubMonitor) Restore() { m.open, m.restored = true, true }

// IsOpen reports whether the monitor holds an open alert.
func (m *HubMonitor) IsOpen() bool { return m.open }
