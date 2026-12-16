package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/olehmushka/dolen/backend/internal/telemetry/domain"
)

var recv = time.Date(2026, 12, 16, 10, 0, 5, 0, time.UTC)

type fakeRepo struct {
	seen map[string]bool
	err  error
}

func (r *fakeRepo) Save(_ context.Context, m domain.Message) (bool, error) {
	if r.err != nil {
		return false, r.err
	}
	id := m.Meta().MsgID
	if r.seen[id] {
		return false, nil
	}
	r.seen[id] = true
	return true, nil
}

type seenCall struct{ hub, node string }

type fakeDevices struct {
	calls []seenCall
	err   error
}

func (d *fakeDevices) RecordHeartbeat(_ context.Context, hub string, at time.Time) error {
	if !at.Equal(recv) {
		return errors.New("wrong time")
	}
	d.calls = append(d.calls, seenCall{hub: hub})
	return d.err
}

func (d *fakeDevices) RecordNodeSeen(_ context.Context, hub, node string, at time.Time) error {
	if !at.Equal(recv) {
		return errors.New("wrong time")
	}
	d.calls = append(d.calls, seenCall{hub: hub, node: node})
	return d.err
}

type fakeHandler struct {
	events []domain.Event
	err    error
}

func (h *fakeHandler) HandleTelemetryEvent(_ context.Context, e domain.Event) error {
	h.events = append(h.events, e)
	return h.err
}

func newSvc(repo *fakeRepo, dev *fakeDevices, hs ...EventHandler) *Service {
	return NewService(repo, dev, hs, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

const (
	hbTopic = "dolen/v0/hub-a/heartbeat"
	hbMsg   = `{"schema_version":"v0","kind":"heartbeat","hub_id":"hub-a","ts":"2026-12-16T10:00:00Z",` +
		`"msg_id":"019b2a3c-4d5e-7f60-8a1b-2c3d4e5f6a70","agent_version":"0.1.0","uptime_s":1}`
	outTopic = "dolen/v0/hub-a/power/node-1/outage"
	outMsg   = `{"schema_version":"v0","kind":"power_outage","hub_id":"hub-a","ts":"2026-12-16T10:00:00Z",` +
		`"msg_id":"019b2a3c-4d5e-7f60-8a1b-2c3d4e5f6a71","node_id":"node-1","state":"started","started_at":"2026-12-16T09:59:00Z"}`
)

func TestIngestStoresOnceAndRaisesOneEvent(t *testing.T) {
	repo := &fakeRepo{seen: map[string]bool{}}
	dev := &fakeDevices{}
	h := &fakeHandler{}
	svc := newSvc(repo, dev, h)
	ctx := context.Background()

	for i, want := range []Outcome{Stored, Duplicate} {
		got, err := svc.Ingest(ctx, hbTopic, []byte(hbMsg), recv)
		if err != nil || got != want {
			t.Fatalf("ingest %d = %v, %v; want %v", i, got, err, want)
		}
	}
	if len(h.events) != 1 {
		t.Fatalf("events = %d, want 1", len(h.events))
	}
	if _, ok := h.events[0].(domain.HeartbeatRecorded); !ok {
		t.Fatalf("event = %T", h.events[0])
	}
	// Duplicates still prove the hub is alive.
	if len(dev.calls) != 2 || dev.calls[0] != (seenCall{hub: "hub-a"}) {
		t.Fatalf("device calls = %+v", dev.calls)
	}
}

func TestIngestNodeMessageRecordsNode(t *testing.T) {
	dev := &fakeDevices{}
	h := &fakeHandler{}
	svc := newSvc(&fakeRepo{seen: map[string]bool{}}, dev, h)
	if _, err := svc.Ingest(context.Background(), outTopic, []byte(outMsg), recv); err != nil {
		t.Fatal(err)
	}
	if len(dev.calls) != 1 || dev.calls[0] != (seenCall{hub: "hub-a", node: "node-1"}) {
		t.Fatalf("device calls = %+v", dev.calls)
	}
	if e, ok := h.events[0].(domain.PowerOutageRecorded); !ok || e.Outage.State != domain.OutageStarted {
		t.Fatalf("event = %#v", h.events[0])
	}
}

func TestIngestInvalidTouchesNothing(t *testing.T) {
	repo := &fakeRepo{seen: map[string]bool{}}
	dev := &fakeDevices{}
	h := &fakeHandler{}
	svc := newSvc(repo, dev, h)
	_, err := svc.Ingest(context.Background(), hbTopic, []byte(`{"kind":"heartbeat"}`), recv)
	if !errors.Is(err, domain.ErrInvalidMessage) {
		t.Fatalf("err = %v, want ErrInvalidMessage", err)
	}
	if len(repo.seen) != 0 || len(dev.calls) != 0 || len(h.events) != 0 {
		t.Fatal("invalid message reached repo, devices or handlers")
	}
}

func TestIngestStorageErrorIsNotInvalid(t *testing.T) {
	dev := &fakeDevices{}
	svc := newSvc(&fakeRepo{err: errors.New("db down")}, dev)
	_, err := svc.Ingest(context.Background(), hbTopic, []byte(hbMsg), recv)
	if err == nil || errors.Is(err, domain.ErrInvalidMessage) {
		t.Fatalf("err = %v, want a storage error", err)
	}
	if len(dev.calls) != 0 {
		t.Fatal("devices updated although the store failed")
	}
}

func TestIngestSideEffectErrorsAreLoggedOnly(t *testing.T) {
	svc := newSvc(&fakeRepo{seen: map[string]bool{}}, &fakeDevices{err: errors.New("x")},
		&fakeHandler{err: errors.New("y")}, &fakeHandler{})
	got, err := svc.Ingest(context.Background(), hbTopic, []byte(hbMsg), recv)
	if err != nil || got != Stored {
		t.Fatalf("ingest = %v, %v; want stored", got, err)
	}
}
