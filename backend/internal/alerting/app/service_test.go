package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/olehmushka/dolen/backend/internal/alerting/domain"
	telemetry "github.com/olehmushka/dolen/backend/internal/telemetry/domain"
)

var t0 = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time               { return c.now }
func (c *fakeClock) set(d time.Duration)          { c.now = t0.Add(d) }
func (c *fakeClock) at(d time.Duration) time.Time { return t0.Add(d) }

// memRepo is an in-memory Repository with the same one-open-alert rule as
// the Postgres unique index.
type memRepo struct {
	mu      sync.Mutex
	alerts  []domain.Alert
	failing error
}

func (r *memRepo) find(kind domain.Kind, hub, node string) int {
	for i, a := range r.alerts {
		if a.Kind == kind && a.HubID == hub && a.NodeID == node && a.ResolvedAt == nil {
			return i
		}
	}
	return -1
}

func (r *memRepo) Open(_ context.Context, a domain.Alert) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failing != nil {
		return false, r.failing
	}
	if r.find(a.Kind, a.HubID, a.NodeID) >= 0 {
		return false, nil
	}
	a.ID = fmt.Sprintf("019b2a40-0000-7000-8000-%012d", len(r.alerts)+1)
	r.alerts = append(r.alerts, a)
	return true, nil
}

func (r *memRepo) Resolve(_ context.Context, kind domain.Kind, hub, node string, at time.Time) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failing != nil {
		return false, r.failing
	}
	i := r.find(kind, hub, node)
	if i < 0 {
		return false, nil
	}
	return true, r.alerts[i].Resolve(at)
}

func (r *memRepo) List(_ context.Context, state domain.State, limit int) ([]domain.Alert, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []domain.Alert
	for _, a := range r.alerts {
		if a.State() == state && len(out) < limit {
			out = append(out, a)
		}
	}
	return out, nil
}

type fakeHubs struct {
	seen map[string]HubSeen
	err  error
}

func (h *fakeHubs) LastSeenAll(context.Context) (map[string]HubSeen, error) { return h.seen, h.err }

type fixture struct {
	svc   *Service
	repo  *memRepo
	hubs  *fakeHubs
	clock *fakeClock
	logs  *bytes.Buffer
}

func newFixture(repo *memRepo) *fixture {
	if repo == nil {
		repo = &memRepo{}
	}
	f := &fixture{repo: repo, hubs: &fakeHubs{}, clock: &fakeClock{now: t0}, logs: &bytes.Buffer{}}
	log := slog.New(slog.NewTextHandler(f.logs, nil))
	f.svc = NewService(Config{InternetDownAfter: 2 * time.Minute, EvalInterval: time.Second}, repo, f.hubs, f.clock, log)
	return f
}

const (
	hub  = "hub-7f3a9c"
	home = "019b2a40-1c2d-7e3f-8a4b-5c6d7e8f9a0b"
)

// check delivers a network check received at the fake clock's time.
func (f *fixture) check(t *testing.T, ok bool) {
	t.Helper()
	now := f.clock.Now()
	e := telemetry.NetworkCheckRecorded{Check: &telemetry.NetworkCheck{
		Envelope: telemetry.Envelope{HubID: hub, HomeID: home, MsgID: "m", TS: now, ReceivedAt: now},
		Check:    "ping", Target: "1.1.1.1", OK: ok,
	}}
	if err := f.svc.HandleTelemetryEvent(context.Background(), e); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) outage(t *testing.T, state string, startedAt time.Time) {
	t.Helper()
	now := f.clock.Now()
	o := &telemetry.PowerOutage{
		Envelope: telemetry.Envelope{HubID: hub, HomeID: home, MsgID: "m", TS: now, ReceivedAt: now},
		NodeID:   "node-01", State: state, StartedAt: startedAt,
	}
	if state == telemetry.OutageEnded {
		o.EndedAt = &now
	}
	if err := f.svc.HandleTelemetryEvent(context.Background(), telemetry.PowerOutageRecorded{Outage: o}); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) tick(t *testing.T) {
	t.Helper()
	if err := f.svc.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) open(t *testing.T) []domain.Alert {
	t.Helper()
	a, err := f.svc.ListAlerts(context.Background(), domain.StateOpen, MaxOpenListed)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestInternetDownOpensAndResolves(t *testing.T) {
	f := newFixture(nil)
	for _, d := range []time.Duration{0, 30 * time.Second, time.Minute, 90 * time.Second, 2 * time.Minute} {
		f.clock.set(d)
		f.check(t, false)
	}
	if n := len(f.open(t)); n != 0 {
		t.Fatalf("open after 2m failing = %d, want 0", n)
	}

	// The tick catches the threshold passing between checks.
	f.clock.set(2*time.Minute + 15*time.Second)
	f.hubs.seen = map[string]HubSeen{hub: {HomeID: home, At: f.clock.at(2 * time.Minute)}}
	f.tick(t)
	open := f.open(t)
	if len(open) != 1 || open[0].Kind != domain.KindInternetDown || open[0].Cause != domain.CauseChecksFailing ||
		!open[0].OpenedAt.Equal(t0) || open[0].HomeID != home {
		t.Fatalf("open = %+v", open)
	}
	if !strings.Contains(f.logs.String(), `msg="alert opened" kind=internet_down hub_id=hub-7f3a9c cause=checks_failing`) {
		t.Fatalf("log = %s", f.logs)
	}

	// More failures and ticks do not open a second alert or log again.
	f.clock.set(3 * time.Minute)
	f.check(t, false)
	f.tick(t)
	if n := strings.Count(f.logs.String(), "alert opened"); n != 1 {
		t.Fatalf("opened logged %d times", n)
	}

	f.clock.set(4 * time.Minute)
	f.check(t, true)
	if n := len(f.open(t)); n != 0 {
		t.Fatalf("open after recovery = %d", n)
	}
	resolved, _ := f.svc.ListAlerts(context.Background(), domain.StateResolved, MaxResolvedListed)
	if len(resolved) != 1 || !resolved[0].ResolvedAt.Equal(f.clock.at(4*time.Minute)) {
		t.Fatalf("resolved = %+v", resolved)
	}
	if !strings.Contains(f.logs.String(), `msg="alert resolved" kind=internet_down hub_id=hub-7f3a9c`) {
		t.Fatalf("log = %s", f.logs)
	}
}

func TestFlappingWithinThresholdOpensNothing(t *testing.T) {
	f := newFixture(nil)
	for i := range 20 {
		f.clock.set(time.Duration(i) * 30 * time.Second)
		f.check(t, i%3 != 0) // fails every third check, 90 s apart
		f.hubs.seen = map[string]HubSeen{hub: {HomeID: home, At: f.clock.Now()}}
		f.tick(t)
	}
	if n := len(f.open(t)); n != 0 {
		t.Fatalf("open = %d, want 0", n)
	}
	if strings.Contains(f.logs.String(), "alert opened") {
		t.Fatalf("log = %s", f.logs)
	}
}

func TestSilentHubFromRegistryOpens(t *testing.T) {
	f := newFixture(nil)
	// A hub known only to the devices registry, e.g. after a restart.
	f.hubs.seen = map[string]HubSeen{hub: {HomeID: home, At: t0}}
	f.clock.set(2*time.Minute + time.Second)
	f.tick(t)
	open := f.open(t)
	if len(open) != 1 || open[0].Cause != domain.CauseHubSilent || !open[0].OpenedAt.Equal(t0) {
		t.Fatalf("open = %+v", open)
	}
	// The hub is heard again with a working check.
	f.clock.set(5 * time.Minute)
	f.check(t, true)
	if n := len(f.open(t)); n != 0 {
		t.Fatalf("open after hub heard = %d", n)
	}
}

func TestRestoredAlertResolvesAfterRestart(t *testing.T) {
	repo := &memRepo{}
	if _, err := repo.Open(context.Background(), domain.NewInternetDown(home, hub, domain.CauseChecksFailing, t0)); err != nil {
		t.Fatal(err)
	}
	f := newFixture(repo)
	if err := f.svc.Restore(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Heard, but no fresh ok check: still open.
	f.clock.set(time.Hour)
	f.hubs.seen = map[string]HubSeen{hub: {HomeID: home, At: f.clock.Now()}}
	f.tick(t)
	if n := len(f.open(t)); n != 1 {
		t.Fatalf("open after restart tick = %d, want 1", n)
	}
	f.check(t, true)
	if n := len(f.open(t)); n != 0 {
		t.Fatalf("open after ok check = %d, want 0", n)
	}
}

func TestPowerOutageOpensAndResolves(t *testing.T) {
	f := newFixture(nil)
	f.clock.set(10 * time.Second)
	f.outage(t, telemetry.OutageStarted, t0)
	f.outage(t, telemetry.OutageStarted, t0) // repeat: still one alert
	open := f.open(t)
	if len(open) != 1 || open[0].Kind != domain.KindPowerOutage || open[0].NodeID != "node-01" || !open[0].OpenedAt.Equal(t0) {
		t.Fatalf("open = %+v", open)
	}
	if !strings.Contains(f.logs.String(), `msg="alert opened" kind=power_outage hub_id=hub-7f3a9c node_id=node-01 opened_at=`) {
		t.Fatalf("log = %s", f.logs)
	}
	f.clock.set(time.Minute)
	f.outage(t, telemetry.OutageEnded, t0)
	if n := len(f.open(t)); n != 0 {
		t.Fatalf("open after ended = %d", n)
	}
}

func TestRepositoryFailureIsRetried(t *testing.T) {
	repo := &memRepo{failing: errors.New("db down")}
	f := newFixture(repo)
	f.check(t, false)
	f.clock.set(3 * time.Minute)
	if err := f.svc.Tick(context.Background()); err == nil {
		t.Fatal("tick: want error while the repository fails")
	}
	repo.failing = nil
	f.tick(t)
	if n := len(f.open(t)); n != 1 {
		t.Fatalf("open after retry = %d, want 1", n)
	}
}

func TestTickEvaluatesKnownHubsWhenRegistryFails(t *testing.T) {
	f := newFixture(nil)
	f.check(t, false)
	f.hubs.err = errors.New("registry down")
	f.clock.set(3 * time.Minute)
	if err := f.svc.Tick(context.Background()); err == nil {
		t.Fatal("tick: want registry error")
	}
	if n := len(f.open(t)); n != 1 {
		t.Fatalf("open = %d, want 1", n)
	}
}

// TestHubWithoutHomeOpensNothing: an alert needs the hub's home (ADR 0006).
func TestHubWithoutHomeOpensNothing(t *testing.T) {
	f := newFixture(nil)
	f.hubs.seen = map[string]HubSeen{"hub-nohome": {At: t0}}
	f.clock.set(10 * time.Minute)
	if err := f.svc.Tick(context.Background()); err == nil || !strings.Contains(err.Error(), "no home") {
		t.Fatalf("tick err = %v, want a no-home error", err)
	}
	if n := len(f.open(t)); n != 0 {
		t.Fatalf("open = %d, want 0", n)
	}
}
