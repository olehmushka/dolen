package domain

import (
	"testing"
	"time"
)

func TestPowerRule(t *testing.T) {
	var m PowerMonitor
	if d := m.ObserveOutage(true, at(0), at(time.Second)); d.Transition != Open || !d.Since.Equal(at(0)) {
		t.Fatalf("started: got %+v, want open since +0", d)
	}
	if d := m.ObserveOutage(false, at(0), at(time.Minute)); d.Transition != Resolve {
		t.Fatalf("ended: got %+v, want resolve", d)
	}
	// A replayed "started" older than the "ended" does not reopen.
	if d := m.ObserveOutage(true, at(0), at(time.Second)); d.Transition != NoChange {
		t.Fatalf("replayed started: got %+v, want no change", d)
	}
}

func TestAlertResolve(t *testing.T) {
	a := NewPowerOutage("home-1", "hub-1", "node-1", at(time.Minute))
	if a.State() != StateOpen {
		t.Fatal("new alert not open")
	}
	if err := a.Resolve(at(0)); err != nil {
		t.Fatal(err)
	}
	if a.State() != StateResolved || !a.ResolvedAt.Equal(a.OpenedAt) {
		t.Fatalf("resolved at %v, want clamped to opened %v", a.ResolvedAt, a.OpenedAt)
	}
	if err := a.Resolve(at(time.Hour)); err != ErrAlreadyResolved {
		t.Fatalf("second resolve: %v", err)
	}
}
