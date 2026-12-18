// Package app holds the telemetry ingest use case and the interfaces it needs.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/olehmushka/dolen/backend/internal/telemetry/domain"
)

// Repository stores telemetry messages.
type Repository interface {
	// Save stores m once per msg_id. It returns false, with no error, when a
	// message with that msg_id is already stored.
	Save(ctx context.Context, m domain.Message) (stored bool, err error)
}

// ErrUnknownHub means the message's hub does not exist, so it has no home.
// Ingest drops such a message (ADR 0006).
var ErrUnknownHub = errors.New("hub has no home")

// DeviceRecorder finds a hub's home and moves a hub's or node's last-seen
// time. adapters.Devices implements it on the devices context.
type DeviceRecorder interface {
	// HomeOf returns the home_id of hub hubID, or ErrUnknownHub.
	HomeOf(ctx context.Context, hubID string) (string, error)
	RecordHeartbeat(ctx context.Context, hubID string, at time.Time) error
	RecordNodeSeen(ctx context.Context, hubID, nodeID string, at time.Time) error
}

// EventHandler reacts to newly stored messages. Alerting (#14) implements it
// and joins the fx group "telemetry_event_handlers".
type EventHandler interface {
	HandleTelemetryEvent(ctx context.Context, e domain.Event) error
}

// Outcome says what Ingest did with a valid message.
type Outcome int

const (
	// Stored means the message was new and is now stored.
	Stored Outcome = iota + 1
	// Duplicate means its msg_id was already stored; nothing changed.
	Duplicate
)

func (o Outcome) String() string {
	switch o {
	case Stored:
		return "stored"
	case Duplicate:
		return "duplicate"
	}
	return "unknown"
}

// Service ingests MQTT messages.
type Service struct {
	repo     Repository
	devices  DeviceRecorder
	handlers []EventHandler
	log      *slog.Logger
}

// NewService builds the service. handlers may be empty.
func NewService(repo Repository, devices DeviceRecorder, handlers []EventHandler, log *slog.Logger) *Service {
	return &Service{repo: repo, devices: devices, handlers: handlers, log: log}
}

// Ingest validates one message, finds the home of its hub, stores it once
// with that home, updates device last-seen and raises its event if it was
// new. receivedAt is the backend's receive time.
//
// Errors: one wrapping domain.ErrInvalidMessage or ErrUnknownHub means drop
// the message; any other error is a lookup or storage failure, and Ingest may be called again with the
// same message (it is idempotent). Device and event handler failures are
// logged, not returned: the message is already stored.
func (s *Service) Ingest(ctx context.Context, topic string, payload []byte, receivedAt time.Time) (Outcome, error) {
	m, err := domain.Parse(topic, payload, receivedAt)
	if err != nil {
		return 0, err
	}
	meta := m.Meta()

	home, err := s.devices.HomeOf(ctx, meta.HubID)
	if err != nil {
		return 0, fmt.Errorf("find home of hub %s: %w", meta.HubID, err)
	}
	m.AssignHome(home)

	stored, err := s.repo.Save(ctx, m)
	if err != nil {
		return 0, fmt.Errorf("save %s %s: %w", m.Kind(), meta.MsgID, err)
	}

	// Every valid message proves the device is alive, duplicates included:
	// last-seen is idempotent and only moves forward.
	s.recordSeen(ctx, m)

	if !stored {
		return Duplicate, nil
	}
	e := domain.Recorded(m)
	for _, h := range s.handlers {
		if err := h.HandleTelemetryEvent(ctx, e); err != nil {
			s.log.Error("telemetry event handler failed",
				"kind", string(m.Kind()), "msg_id", meta.MsgID, "err", err)
		}
	}
	return Stored, nil
}

func (s *Service) recordSeen(ctx context.Context, m domain.Message) {
	meta := m.Meta()
	var err error
	switch m := m.(type) {
	case *domain.PowerReading:
		err = s.devices.RecordNodeSeen(ctx, meta.HubID, m.NodeID, meta.ReceivedAt)
	case *domain.PowerOutage:
		err = s.devices.RecordNodeSeen(ctx, meta.HubID, m.NodeID, meta.ReceivedAt)
	default:
		err = s.devices.RecordHeartbeat(ctx, meta.HubID, meta.ReceivedAt)
	}
	if err != nil {
		s.log.Error("record device last-seen failed",
			"kind", string(m.Kind()), "hub_id", meta.HubID, "msg_id", meta.MsgID, "err", err)
	}
}
