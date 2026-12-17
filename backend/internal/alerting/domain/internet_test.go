package domain

import (
	"testing"
	"time"
)

const threshold = 2 * time.Minute

var t0 = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

// at is t0 plus d: the fake clock.
func at(d time.Duration) time.Time { return t0.Add(d) }

// step is one observation or evaluation on the fake clock.
type step struct {
	d      time.Duration
	check  string // "" = no check, just evaluate (a tick)
	target string
	ok     bool
	seen   bool // ObserveSeen at d (a heartbeat)
	want   Transition
	cause  Cause
}

func check(d time.Duration, target string, ok bool) step {
	return step{d: d, check: "ping", target: target, ok: ok}
}
func tick(d time.Duration, want Transition, cause Cause) step {
	return step{d: d, want: want, cause: cause}
}
func seen(d time.Duration) step { return step{d: d, seen: true} }

// run applies steps; every step is followed by an Evaluate at its time, and
// an Open or Resolve decision is applied as the app would after storing it.
func run(t *testing.T, m *HubMonitor, steps []step) {
	t.Helper()
	for i, s := range steps {
		now := at(s.d)
		switch {
		case s.check != "":
			m.ObserveCheck(s.check, s.target, s.ok, now, now)
		case s.seen:
			m.ObserveSeen(now)
		}
		got := m.Evaluate(now)
		if got.Transition != s.want || got.Cause != s.cause {
			t.Fatalf("step %d at +%s: got %+v, want transition %d cause %q", i, s.d, got, s.want, s.cause)
		}
		switch got.Transition {
		case Open:
			m.Opened()
		case Resolve:
			m.Resolved()
		}
	}
}

func TestInternetRule(t *testing.T) {
	cases := []struct {
		name  string
		steps []step
	}{
		{"failing longer than threshold opens", []step{
			check(0, "1.1.1.1", false),
			check(time.Minute, "1.1.1.1", false),
			tick(threshold, NoChange, CauseNone), // exactly the threshold is not longer
			{d: threshold + time.Second, check: "ping", target: "1.1.1.1", want: Open, cause: CauseChecksFailing},
		}},
		{"flapping within threshold opens nothing", []step{
			check(0, "1.1.1.1", false),
			check(90*time.Second, "1.1.1.1", true),
			check(100*time.Second, "1.1.1.1", false),
			check(3*time.Minute, "1.1.1.1", true),
			check(200*time.Second, "1.1.1.1", false),
			tick(4*time.Minute, NoChange, CauseNone), // failing 40 s only
			check(4*time.Minute+10*time.Second, "1.1.1.1", true),
			tick(10*time.Minute, Open, CauseHubSilent), // then silence is its own condition
		}},
		{"recovery resolves", []step{
			check(0, "1.1.1.1", false),
			tick(3*time.Minute, Open, CauseChecksFailing), // failing wins over silent
			{d: 3*time.Minute + time.Second, check: "ping", target: "1.1.1.1", ok: false},
			{d: 4 * time.Minute, check: "ping", target: "1.1.1.1", ok: true, want: Resolve},
			tick(4*time.Minute+time.Second, NoChange, CauseNone),
		}},
		{"checks failing opens, recovery resolves", []step{
			check(0, "1.1.1.1", false),
			check(time.Minute, "1.1.1.1", false),
			{d: 150 * time.Second, check: "ping", target: "1.1.1.1", want: Open, cause: CauseChecksFailing},
			check(160*time.Second, "1.1.1.1", false),
			{d: 170 * time.Second, check: "ping", target: "1.1.1.1", ok: true, want: Resolve},
		}},
		{"one dead target among live ok targets opens nothing", []step{
			check(0, "1.1.1.1", true),
			check(0, "8.8.8.8", true),
			check(0, "9.9.9.9", false),
			check(time.Minute, "1.1.1.1", true),
			check(time.Minute, "9.9.9.9", false),
			check(2*time.Minute, "8.8.8.8", true),
			check(3*time.Minute, "1.1.1.1", true),
			check(3*time.Minute, "9.9.9.9", false),
			tick(3*time.Minute, NoChange, CauseNone),
			check(10*time.Minute, "8.8.8.8", true),
			check(10*time.Minute, "9.9.9.9", false),
			tick(10*time.Minute, NoChange, CauseNone), // 1.1.1.1 expired, 8.8.8.8 still ok
		}},
		{"target that stops reporting expires", []step{
			check(0, "1.1.1.1", true), // A: ok once, then removed from the agent config
			check(0, "192.0.2.1", false),
			check(time.Minute, "192.0.2.1", false),
			check(2*time.Minute, "192.0.2.1", false),
			tick(2*time.Minute, NoChange, CauseNone), // A still live: exactly staleAfter old
			// A expired, B failing for longer than the threshold.
			{d: 2*time.Minute + 10*time.Second, check: "ping", target: "192.0.2.1", want: Open, cause: CauseChecksFailing},
		}},
		{"only expired targets and hub still heard opens nothing", []step{
			check(0, "1.1.1.1", false),
			seen(time.Minute),
			seen(3 * time.Minute),
			seen(10 * time.Minute),
			tick(10*time.Minute, NoChange, CauseNone),
		}},
		{"all targets failing counts from the last one to fail", []step{
			check(0, "1.1.1.1", false),
			check(0, "9.9.9.9", true),
			check(time.Minute, "9.9.9.9", false), // all failing from +1m
			check(2*time.Minute, "1.1.1.1", false),
			tick(3*time.Minute, NoChange, CauseNone),
			tick(3*time.Minute+time.Second, Open, CauseChecksFailing),
		}},
		{"hub silent longer than threshold opens", []step{
			seen(0),
			tick(threshold, NoChange, CauseNone),
			tick(threshold+time.Second, Open, CauseHubSilent),
			{d: 5 * time.Minute, seen: true, want: Resolve}, // no checks known: heard is enough
			tick(5*time.Minute, NoChange, CauseNone),
		}},
		{"silent then heard but still failing stays open", []step{
			check(0, "1.1.1.1", true),
			tick(3*time.Minute, Open, CauseHubSilent),
			check(4*time.Minute, "1.1.1.1", false),
			tick(5*time.Minute, NoChange, CauseNone),
			{d: 6 * time.Minute, check: "ping", target: "1.1.1.1", ok: true, want: Resolve},
			tick(6*time.Minute, NoChange, CauseNone),
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			run(t, NewHubMonitor(threshold), c.steps)
		})
	}
}

func TestInternetRuleSilentThenHeardResolves(t *testing.T) {
	// The last step of "silent then heard but still failing" resolves on the
	// ok check itself; check it explicitly.
	m := NewHubMonitor(threshold)
	m.ObserveCheck("ping", "1.1.1.1", true, at(0), at(0))
	if d := m.Evaluate(at(3 * time.Minute)); d.Transition != Open {
		t.Fatalf("got %+v, want open", d)
	}
	m.Opened()
	m.ObserveCheck("ping", "1.1.1.1", false, at(4*time.Minute), at(4*time.Minute))
	if d := m.Evaluate(at(4 * time.Minute)); d.Transition != NoChange {
		t.Fatalf("heard but failing: got %+v, want no change", d)
	}
	m.ObserveCheck("ping", "1.1.1.1", true, at(5*time.Minute), at(5*time.Minute))
	if d := m.Evaluate(at(5 * time.Minute)); d.Transition != Resolve {
		t.Fatalf("got %+v, want resolve", d)
	}
}

func TestInternetRuleIgnoresOlderResult(t *testing.T) {
	m := NewHubMonitor(threshold)
	m.ObserveCheck("ping", "1.1.1.1", true, at(time.Minute), at(time.Minute))
	// A replayed failure from before the ok result arrives later.
	m.ObserveCheck("ping", "1.1.1.1", false, at(0), at(90*time.Second))
	if d := m.Evaluate(at(3 * time.Minute)); d.Transition != NoChange {
		t.Fatalf("got %+v, want no change", d)
	}
}

func TestInternetRuleOpenSince(t *testing.T) {
	m := NewHubMonitor(threshold)
	m.ObserveCheck("dns", "resolver", false, at(10*time.Second), at(10*time.Second))
	d := m.Evaluate(at(3 * time.Minute))
	if d.Transition != Open || !d.Since.Equal(at(10*time.Second)) {
		t.Fatalf("got %+v, want open since +10s", d)
	}
}

func TestInternetRuleRestoredNeedsFreshOK(t *testing.T) {
	m := NewHubMonitor(threshold)
	m.Restore()
	m.ObserveSeen(at(0))
	if d := m.Evaluate(at(0)); d.Transition != NoChange {
		t.Fatalf("heard without a check: got %+v, want no change", d)
	}
	m.ObserveCheck("ping", "1.1.1.1", false, at(10*time.Second), at(10*time.Second))
	if d := m.Evaluate(at(10 * time.Second)); d.Transition != NoChange {
		t.Fatalf("failing check: got %+v, want no change", d)
	}
	m.ObserveCheck("ping", "1.1.1.1", true, at(20*time.Second), at(20*time.Second))
	if d := m.Evaluate(at(20 * time.Second)); d.Transition != Resolve {
		t.Fatalf("ok check: got %+v, want resolve", d)
	}
}

func TestInternetRuleNoObservationsNoAlert(t *testing.T) {
	if d := NewHubMonitor(threshold).Evaluate(at(time.Hour)); d.Transition != NoChange {
		t.Fatalf("got %+v", d)
	}
}

func TestInternetRuleTargetCap(t *testing.T) {
	m := NewHubMonitor(threshold)
	for i := range MaxTargetsPerHub + 10 {
		m.ObserveCheck("ping", string(rune('a'+i)), true, at(time.Duration(i)*time.Second), at(0))
	}
	if len(m.checks) != MaxTargetsPerHub {
		t.Fatalf("targets = %d, want %d", len(m.checks), MaxTargetsPerHub)
	}
}

func TestInternetRuleExpiredTargetOpensSinceLiveFailure(t *testing.T) {
	// A is ok and stops reporting at +10s; B fails from +30s. Since is when
	// every live target started failing: B's streak, not A's expiry.
	m := NewHubMonitor(threshold)
	m.ObserveCheck("ping", "A", true, at(10*time.Second), at(10*time.Second))
	for d := 30 * time.Second; d <= 3*time.Minute; d += 10 * time.Second {
		m.ObserveCheck("ping", "B", false, at(d), at(d))
		got := m.Evaluate(at(d))
		switch {
		case d <= 2*time.Minute+30*time.Second: // A live until +2m10s, then B failing for 2m or less
			if got.Transition != NoChange {
				t.Fatalf("at +%s: got %+v, want no change", d, got)
			}
		default:
			if got.Transition != Open || got.Cause != CauseChecksFailing || !got.Since.Equal(at(30*time.Second)) {
				t.Fatalf("at +%s: got %+v, want checks_failing since +30s", d, got)
			}
			return
		}
	}
	t.Fatal("never opened")
}

func TestInternetRuleExpiredOKDoesNotResolve(t *testing.T) {
	m := NewHubMonitor(threshold)
	m.ObserveCheck("ping", "A", true, at(0), at(0))
	m.ObserveCheck("ping", "B", false, at(0), at(0))
	for d := 10 * time.Second; d <= 5*time.Minute; d += 10 * time.Second {
		m.ObserveCheck("ping", "B", false, at(d), at(d))
		if got := m.Evaluate(at(d)); got.Transition == Open {
			m.Opened()
		} else if got.Transition == Resolve {
			t.Fatalf("at +%s: resolved on an expired ok result", d)
		}
	}
	if !m.IsOpen() {
		t.Fatal("never opened")
	}
	m.ObserveCheck("ping", "B", true, at(5*time.Minute+10*time.Second), at(5*time.Minute+10*time.Second))
	if got := m.Evaluate(at(5*time.Minute + 10*time.Second)); got.Transition != Resolve {
		t.Fatalf("fresh ok: got %+v, want resolve", got)
	}
}

func TestInternetRuleSilenceExpiresNothing(t *testing.T) {
	// The hub goes quiet after failing: the failing results stay live, so
	// the cause is checks_failing, as before expiry existed.
	m := NewHubMonitor(threshold)
	m.ObserveCheck("ping", "A", true, at(0), at(0))
	m.ObserveCheck("ping", "A", false, at(10*time.Second), at(10*time.Second))
	got := m.Evaluate(at(time.Hour))
	if got.Transition != Open || got.Cause != CauseChecksFailing || !got.Since.Equal(at(10*time.Second)) {
		t.Fatalf("got %+v, want checks_failing since +10s", got)
	}
}

func TestInternetRuleStreakRestartsAfterExpiry(t *testing.T) {
	// A fails, stops reporting while the hub keeps talking, then fails
	// again: its streak starts at the new failure, not the old one.
	m := NewHubMonitor(threshold)
	m.ObserveCheck("ping", "A", false, at(0), at(0))
	m.ObserveSeen(at(5 * time.Minute))
	m.ObserveCheck("ping", "A", false, at(6*time.Minute), at(6*time.Minute))
	if got := m.Evaluate(at(6*time.Minute + time.Second)); got.Transition != NoChange {
		t.Fatalf("got %+v, want no change", got)
	}
	got := m.Evaluate(at(8*time.Minute + time.Second))
	if got.Transition != Open || !got.Since.Equal(at(6*time.Minute)) {
		t.Fatalf("got %+v, want open since +6m", got)
	}
}

func TestInternetRuleReplayNeverOverwritesNewer(t *testing.T) {
	// Replayed older results (by ts) arriving late neither replace the newer
	// result nor refresh its expiry.
	m := NewHubMonitor(threshold)
	m.ObserveCheck("ping", "A", false, at(time.Minute), at(time.Minute))
	m.ObserveCheck("ping", "B", true, at(time.Minute), at(time.Minute))
	m.ObserveCheck("ping", "B", false, at(0), at(90*time.Second)) // replayed, older ts
	if got := m.Evaluate(at(90 * time.Second)); got.Transition != NoChange {
		t.Fatalf("got %+v, want no change: B's newer ok result must stand", got)
	}
	for d := 2 * time.Minute; d < 4*time.Minute; d += 30 * time.Second {
		m.ObserveCheck("ping", "A", false, at(d), at(d))
	}
	m.ObserveCheck("ping", "B", true, at(30*time.Second), at(4*time.Minute)) // replayed ok, older ts
	m.ObserveCheck("ping", "A", false, at(4*time.Minute), at(4*time.Minute))
	got := m.Evaluate(at(4 * time.Minute))
	if got.Transition != Open || got.Cause != CauseChecksFailing {
		t.Fatalf("got %+v, want open: B's ok from +1m expired, replay must not refresh it", got)
	}
}
