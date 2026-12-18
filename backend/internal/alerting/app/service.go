// Package app holds the alerting use cases and the interfaces they need.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/olehmushka/dolen/backend/internal/alerting/domain"
	telemetry "github.com/olehmushka/dolen/backend/internal/telemetry/domain"
)

// Limits on how many alerts a list returns.
const (
	MaxOpenListed     = 1000
	MaxResolvedListed = 100
)

// Repository stores alerts. At most one alert per (kind, hub, node) is open.
type Repository interface {
	// Open stores a as open. It returns false, with no error, when an alert
	// with the same kind, hub and node is already open.
	Open(ctx context.Context, a domain.Alert) (opened bool, err error)
	// Resolve resolves the open alert for kind, hub and node at at. It
	// returns false, with no error, when none is open.
	Resolve(ctx context.Context, kind domain.Kind, hubID, nodeID string, at time.Time) (resolved bool, err error)
	// List returns up to limit alerts in state: open ones oldest first,
	// resolved ones most recently resolved first.
	List(ctx context.Context, state domain.State, limit int) ([]domain.Alert, error)
}

// HubSeen is one hub's home and backend-clock last-seen time.
type HubSeen struct {
	HomeID string
	At     time.Time
}

// HubsLastSeen returns HubSeen for every known hub, by hub id. The devices
// context provides it.
type HubsLastSeen interface {
	LastSeenAll(ctx context.Context) (map[string]HubSeen, error)
}

// Clock returns the backend's current time; tests pass a fake.
type Clock interface {
	Now() time.Time
}

// Config holds the rule settings.
type Config struct {
	// InternetDownAfter is the internet-down threshold (2 min by default).
	// A check target's result also expires after it (see HubMonitor).
	InternetDownAfter time.Duration
	// EvalInterval is how often Tick runs, catching silent hubs and
	// thresholds passing between messages.
	EvalInterval time.Duration
}

type nodeKey struct{ hub, node string }

// Service runs the alert rules. It reacts to telemetry events and to a
// periodic Tick. Rule state lives in memory; open alerts are reloaded at
// start with Restore.
type Service struct {
	cfg   Config
	repo  Repository
	hubs  HubsLastSeen
	clock Clock
	log   *slog.Logger

	mu    sync.Mutex        // guards the maps and serialises every transition
	homes map[string]string // hub id to home id
	hubMs map[string]*domain.HubMonitor
	power map[nodeKey]*domain.PowerMonitor
}

// NewService builds the service with no rule state.
func NewService(cfg Config, repo Repository, hubs HubsLastSeen, clock Clock, log *slog.Logger) *Service {
	return &Service{
		cfg: cfg, repo: repo, hubs: hubs, clock: clock, log: log,
		homes: map[string]string{},
		hubMs: map[string]*domain.HubMonitor{},
		power: map[nodeKey]*domain.PowerMonitor{},
	}
}

// Restore loads the open internet_down alerts so they can still resolve
// after a restart. Open power alerts need no state: "ended" resolves them.
func (s *Service) Restore(ctx context.Context) error {
	open, err := s.repo.List(ctx, domain.StateOpen, MaxOpenListed)
	if err != nil {
		return fmt.Errorf("restore open alerts: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range open {
		if a.Kind == domain.KindInternetDown {
			s.homes[a.HubID] = a.HomeID
			s.hub(a.HubID).Restore()
		}
	}
	return nil
}

// ListAlerts returns alerts in state, at most limit.
func (s *Service) ListAlerts(ctx context.Context, state domain.State, limit int) ([]domain.Alert, error) {
	alerts, err := s.repo.List(ctx, state, limit)
	if err != nil {
		return nil, fmt.Errorf("list %s alerts: %w", state, err)
	}
	return alerts, nil
}

// HandleTelemetryEvent implements the telemetry context's EventHandler. Any
// message proves the hub is heard; network checks and power outages feed
// their rules.
func (s *Service) HandleTelemetryEvent(ctx context.Context, e telemetry.Event) error {
	meta := e.Message().Meta()
	s.mu.Lock()
	defer s.mu.Unlock()

	s.homes[meta.HubID] = meta.HomeID
	m := s.hub(meta.HubID)
	m.ObserveSeen(meta.ReceivedAt)
	var powerErr error
	switch ev := e.(type) {
	case telemetry.NetworkCheckRecorded:
		c := ev.Check
		m.ObserveCheck(c.Check, c.Target, c.OK, c.TS, c.ReceivedAt)
	case telemetry.PowerOutageRecorded:
		powerErr = s.observeOutage(ctx, ev.Outage)
	}
	return errors.Join(powerErr, s.evaluate(ctx, meta.HubID, m, s.clock.Now()))
}

// Tick refreshes last-seen times from the devices registry and evaluates
// every hub at the current time. A registry failure is returned after the
// hubs already known have been evaluated.
func (s *Service) Tick(ctx context.Context) error {
	seen, seenErr := s.hubs.LastSeenAll(ctx)
	if seenErr != nil {
		seenErr = fmt.Errorf("load hub last-seen: %w", seenErr)
	}
	now := s.clock.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, hs := range seen {
		s.homes[id] = hs.HomeID
		s.hub(id).ObserveSeen(hs.At)
	}
	errs := []error{seenErr}
	for _, id := range slices.Sorted(maps.Keys(s.hubMs)) {
		errs = append(errs, s.evaluate(ctx, id, s.hubMs[id], now))
	}
	return errors.Join(errs...)
}

// Run calls Tick every EvalInterval until ctx is cancelled, logging errors.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(s.cfg.EvalInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.Tick(ctx); err != nil && ctx.Err() == nil {
				s.log.Error("alert evaluation failed", "err", err)
			}
		}
	}
}

func (s *Service) hub(id string) *domain.HubMonitor {
	m, ok := s.hubMs[id]
	if !ok {
		m = domain.NewHubMonitor(s.cfg.InternetDownAfter)
		s.hubMs[id] = m
	}
	return m
}

// evaluate applies the internet-down rule for one hub. The monitor's state
// changes only after the repository accepted the change, so a failed write
// is retried on the next event or tick.
func (s *Service) evaluate(ctx context.Context, hubID string, m *domain.HubMonitor, now time.Time) error {
	d := m.Evaluate(now)
	switch d.Transition {
	case domain.Open:
		home := s.homes[hubID]
		if home == "" {
			return fmt.Errorf("open internet_down alert for hub %s: hub has no home", hubID)
		}
		a := domain.NewInternetDown(home, hubID, d.Cause, d.Since)
		if err := s.open(ctx, a); err != nil {
			return err
		}
		m.Opened()
	case domain.Resolve:
		if err := s.resolve(ctx, domain.KindInternetDown, hubID, "", now); err != nil {
			return err
		}
		m.Resolved()
	}
	return nil
}

func (s *Service) observeOutage(ctx context.Context, o *telemetry.PowerOutage) error {
	k := nodeKey{o.HubID, o.NodeID}
	pm, ok := s.power[k]
	if !ok {
		pm = &domain.PowerMonitor{}
		s.power[k] = pm
	}
	d := pm.ObserveOutage(o.State == telemetry.OutageStarted, o.StartedAt, o.TS)
	switch d.Transition {
	case domain.Open:
		return s.open(ctx, domain.NewPowerOutage(o.HomeID, o.HubID, o.NodeID, d.Since))
	case domain.Resolve:
		at := o.ReceivedAt
		if o.EndedAt != nil {
			at = *o.EndedAt
		}
		return s.resolve(ctx, domain.KindPowerOutage, o.HubID, o.NodeID, at)
	}
	return nil
}

func (s *Service) open(ctx context.Context, a domain.Alert) error {
	opened, err := s.repo.Open(ctx, a)
	if err != nil {
		return fmt.Errorf("open %s alert for hub %s: %w", a.Kind, a.HubID, err)
	}
	if opened {
		extra := []slog.Attr{slog.Time("opened_at", a.OpenedAt)}
		if a.Cause != domain.CauseNone {
			extra = append([]slog.Attr{slog.String("cause", string(a.Cause))}, extra...)
		}
		s.log.Info("alert opened", s.attrs(a.Kind, a.HubID, a.NodeID, extra...)...)
	}
	return nil
}

func (s *Service) resolve(ctx context.Context, kind domain.Kind, hubID, nodeID string, at time.Time) error {
	resolved, err := s.repo.Resolve(ctx, kind, hubID, nodeID, at)
	if err != nil {
		return fmt.Errorf("resolve %s alert for hub %s: %w", kind, hubID, err)
	}
	if resolved {
		s.log.Info("alert resolved", s.attrs(kind, hubID, nodeID, slog.Time("resolved_at", at.UTC()))...)
	}
	return nil
}

func (s *Service) attrs(kind domain.Kind, hubID, nodeID string, extra ...slog.Attr) []any {
	out := []any{slog.String("kind", string(kind)), slog.String("hub_id", hubID)}
	if nodeID != "" {
		out = append(out, slog.String("node_id", nodeID))
	}
	for _, a := range extra {
		out = append(out, a)
	}
	return out
}
