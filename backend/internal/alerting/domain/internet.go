package domain

import "time"

// MaxTargetsPerHub caps the check targets remembered per hub. Targets come
// from the agent's config (a handful), but the value is untrusted input, so
// the map must not grow without bound. The least recently received result
// is evicted.
const MaxTargetsPerHub = 16

type checkResult struct {
	ok           bool
	ts           time.Time // producer clock: orders results only
	receivedAt   time.Time // backend clock: decides when the result expires
	failingSince time.Time // backend clock: start of this target's failure streak; zero if ok
}

// HubMonitor is the internet-down rule for one hub. Durations are measured
// on the backend clock (receive times, last-seen, now); the agent's ts only
// orders results, so a late replayed result never overwrites a newer one.
//
// A target's latest result is live while it was received no more than
// staleAfter before the hub was last heard. An expired result is ignored,
// so a target the agent no longer reports (removed from its config, dropped
// by a buffer) cannot keep the alert from opening, or let it resolve. Expiry
// is measured against last-seen, not now: while the hub is silent nothing
// expires, and silence stays the hub_silent condition's job.
//
// It opens when, for longer than the threshold, either every live target's
// latest result failed (CauseChecksFailing) or nothing was heard from the
// hub (CauseHubSilent). No live target is not evidence of an outage: it
// opens nothing. Once open, it resolves as soon as the hub is heard again
// and at least one live target's latest result is ok (or, if no check was
// ever recorded, as soon as the hub is heard); there is no threshold on the
// way back, so recovery never bounces.
//
// Evaluate does not change state: the caller reports the outcome with
// Opened or Resolved after it has been stored.
type HubMonitor struct {
	threshold  time.Duration
	staleAfter time.Duration
	checks     map[string]checkResult // key: check + " " + target
	lastSeen   time.Time

	open     bool
	restored bool // open alert loaded at start: needs a fresh ok check to resolve
}

// NewHubMonitor builds a monitor with no observations and no open alert.
// Results expire after the threshold too: 12 agent intervals of 10 s at the
// default 2 minutes, and no extra setting.
func NewHubMonitor(threshold time.Duration) *HubMonitor {
	return &HubMonitor{threshold: threshold, staleAfter: threshold, checks: map[string]checkResult{}}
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
	key := check + " " + target
	prev, found := m.checks[key]
	// Judged before this message moves last-seen: was the previous result
	// still live, i.e. had the hub not been heard for long without it?
	prevLive := found && m.live(prev)
	m.ObserveSeen(receivedAt)
	if found && ts.Before(prev.ts) {
		return
	}
	if !found && len(m.checks) >= MaxTargetsPerHub {
		m.evictOldest()
	}
	r := checkResult{ok: ok, ts: ts, receivedAt: receivedAt}
	if !ok {
		// A streak continues only from a live failure. If the target had
		// expired, it was not counted meanwhile, so the streak restarts.
		r.failingSince = receivedAt
		if prevLive && !prev.ok {
			r.failingSince = prev.failingSince
		}
	}
	m.checks[key] = r
	if ok {
		m.restored = false
	}
}

func (m *HubMonitor) evictOldest() {
	var (
		oldestKey string
		oldest    time.Time
		first     = true
	)
	for k, r := range m.checks {
		if first || r.receivedAt.Before(oldest) {
			oldestKey, oldest, first = k, r.receivedAt, false
		}
	}
	delete(m.checks, oldestKey)
}

func (m *HubMonitor) live(r checkResult) bool {
	return m.lastSeen.Sub(r.receivedAt) <= m.staleAfter
}

// liveState reports whether any live result is ok, and when every live
// target started failing: the latest failure-streak start among them, zero
// when there is no live target or one of them is ok.
func (m *HubMonitor) liveState() (anyOK bool, failingSince time.Time) {
	for _, r := range m.checks {
		if !m.live(r) {
			continue
		}
		if r.ok {
			return true, time.Time{}
		}
		if r.failingSince.After(failingSince) {
			failingSince = r.failingSince
		}
	}
	return false, failingSince
}

// Evaluate decides, at backend time now, whether an alert opens or resolves.
func (m *HubMonitor) Evaluate(now time.Time) Decision {
	silent := !m.lastSeen.IsZero() && now.Sub(m.lastSeen) > m.threshold
	anyOK, failingSince := m.liveState()
	if !m.open {
		switch {
		case !failingSince.IsZero() && now.Sub(failingSince) > m.threshold:
			return Decision{Transition: Open, Cause: CauseChecksFailing, Since: failingSince}
		case silent:
			return Decision{Transition: Open, Cause: CauseHubSilent, Since: m.lastSeen}
		}
		return Decision{}
	}
	if m.lastSeen.IsZero() || silent || m.restored {
		return Decision{}
	}
	if len(m.checks) > 0 && !anyOK {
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
