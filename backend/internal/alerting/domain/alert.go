// Package domain holds the alerting rules and the alert lifecycle. It
// imports nothing from outer layers: time is always passed in, so the rules
// are tested with plain time values (a fake clock).
package domain

import (
	"errors"
	"time"
)

// ErrAlreadyResolved means Resolve was called on a resolved alert.
var ErrAlreadyResolved = errors.New("alert already resolved")

// Kind is what an alert is about.
type Kind string

const (
	// KindInternetDown: the hub's internet checks fail, or the hub is silent.
	KindInternetDown Kind = "internet_down"
	// KindPowerOutage: a power node reports mains lost.
	KindPowerOutage Kind = "power_outage"
)

// Cause says which internet-down condition opened an alert. Power alerts
// have no cause.
type Cause string

const (
	CauseNone Cause = ""
	// CauseChecksFailing: every check target's latest result failed for
	// longer than the threshold.
	CauseChecksFailing Cause = "checks_failing"
	// CauseHubSilent: the hub sent nothing for longer than the threshold.
	CauseHubSilent Cause = "hub_silent"
)

// State is an alert's lifecycle state.
type State string

const (
	StateOpen     State = "open"
	StateResolved State = "resolved"
)

// Alert is one incident: opened once, resolved once. At most one alert per
// (Kind, HubID, NodeID) is open at a time.
type Alert struct {
	// ID is a UUIDv7 that storage assigns (ADR 0005); empty until stored.
	ID string
	// HomeID is the home of the hub (ADR 0006).
	HomeID string
	Kind   Kind
	HubID  string
	NodeID string // empty for internet_down
	Cause  Cause
	// OpenedAt is when the condition began: the first all-failing check,
	// the hub's last-seen time, or the node's outage start.
	OpenedAt   time.Time
	ResolvedAt *time.Time
}

// NewInternetDown opens an internet_down alert for hub hubID of home homeID.
func NewInternetDown(homeID, hubID string, cause Cause, since time.Time) Alert {
	return Alert{HomeID: homeID, Kind: KindInternetDown, HubID: hubID, Cause: cause, OpenedAt: since.UTC()}
}

// NewPowerOutage opens a power_outage alert for node nodeID behind hub hubID
// of home homeID.
func NewPowerOutage(homeID, hubID, nodeID string, startedAt time.Time) Alert {
	return Alert{HomeID: homeID, Kind: KindPowerOutage, HubID: hubID, NodeID: nodeID, OpenedAt: startedAt.UTC()}
}

// State reports whether the alert is open or resolved.
func (a Alert) State() State {
	if a.ResolvedAt == nil {
		return StateOpen
	}
	return StateResolved
}

// Resolve closes the alert at at, never earlier than it opened.
func (a *Alert) Resolve(at time.Time) error {
	if a.ResolvedAt != nil {
		return ErrAlreadyResolved
	}
	at = at.UTC()
	if at.Before(a.OpenedAt) {
		at = a.OpenedAt
	}
	a.ResolvedAt = &at
	return nil
}

// Transition is what a rule decides after an observation or a tick.
type Transition int

const (
	NoChange Transition = iota
	Open
	Resolve
)

// Decision is a rule's output: open with a cause since a time, resolve, or
// nothing.
type Decision struct {
	Transition Transition
	Cause      Cause
	Since      time.Time
}
