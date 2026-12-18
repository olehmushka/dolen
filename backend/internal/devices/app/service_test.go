package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/olehmushka/dolen/backend/internal/devices/domain"
)

var t0 = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

const testHome = "019b2a40-1c2d-7e3f-8a4b-5c6d7e8f9a0b"

// memRepo is an in-memory HubRepository.
type memRepo struct {
	mu   sync.Mutex
	hubs map[domain.HubID]*domain.Hub
	err  error
}

func newMemRepo(hubs ...domain.HubID) *memRepo {
	r := &memRepo{hubs: map[domain.HubID]*domain.Hub{}}
	for _, id := range hubs {
		r.hubs[id] = domain.NewHub(id, testHome, t0)
	}
	return r
}

func (r *memRepo) UpdateHub(_ context.Context, id domain.HubID, fn func(*domain.Hub) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return r.err
	}
	h, ok := r.hubs[id]
	if !ok {
		return domain.ErrHubNotFound
	}
	// Work on a copy so a failing fn leaves the stored hub untouched.
	c := domain.RestoreHub(h.ID(), h.HomeID(), h.FirstSeen(), h.LastSeen(), h.Nodes())
	if err := fn(c); err != nil {
		return err
	}
	r.hubs[id] = c
	return nil
}

// knownHomes lists the homes InsertHub accepts; testHome and otherHome.
var knownHomes = map[string]bool{testHome: true, otherHome: true}

const otherHome = "019b2a40-1c2d-7e3f-8a4b-5c6d7e8f9a0c"

func (r *memRepo) InsertHub(_ context.Context, h *domain.Hub) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return false, r.err
	}
	if !knownHomes[h.HomeID()] {
		return false, domain.ErrHomeNotFound
	}
	if _, ok := r.hubs[h.ID()]; ok {
		return false, nil
	}
	r.hubs[h.ID()] = h
	return true, nil
}

func (r *memRepo) GetHub(_ context.Context, id domain.HubID) (*domain.Hub, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return nil, r.err
	}
	h, ok := r.hubs[id]
	if !ok {
		return nil, domain.ErrHubNotFound
	}
	return h, nil
}

func (r *memRepo) ListHubs(context.Context) ([]*domain.Hub, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return nil, r.err
	}
	out := make([]*domain.Hub, 0, len(r.hubs))
	for _, h := range r.hubs {
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b *domain.Hub) int { return strings.Compare(string(a.ID()), string(b.ID())) })
	return out, nil
}

func TestRecordHeartbeatUpdates(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newMemRepo("hub-1"))

	for _, at := range []time.Time{t0, t0.Add(time.Minute), t0.Add(30 * time.Second)} {
		if err := svc.RecordHeartbeat(ctx, "hub-1", at); err != nil {
			t.Fatal(err)
		}
	}
	got, err := svc.LastSeen(ctx, "hub-1")
	if err != nil {
		t.Fatal(err)
	}
	if want := t0.Add(time.Minute); !got.Equal(want) {
		t.Fatalf("last seen = %v, want %v (older heartbeat must not move it back)", got, want)
	}
	hubs, err := svc.ListHubs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(hubs) != 1 || !hubs[0].FirstSeen().Equal(t0) {
		t.Fatalf("hubs = %+v, want one hub first seen at t0", hubs)
	}
	home, err := svc.HomeOf(ctx, "hub-1")
	if err != nil || home != testHome {
		t.Fatalf("HomeOf = %q, %v; want %q", home, err, testHome)
	}
}

// TestUnknownHubNotRegistered: since #51 no message registers a hub.
func TestUnknownHubNotRegistered(t *testing.T) {
	ctx := context.Background()
	repo := newMemRepo()
	svc := NewService(repo)
	checks := map[string]error{
		"heartbeat": svc.RecordHeartbeat(ctx, "hub-x", t0),
		"node":      svc.RecordNodeSeen(ctx, "hub-x", "node-1", t0),
		"last seen": func() error { _, err := svc.LastSeen(ctx, "hub-x"); return err }(),
		"home of":   func() error { _, err := svc.HomeOf(ctx, "hub-x"); return err }(),
	}
	for name, err := range checks {
		if !errors.Is(err, domain.ErrHubNotFound) {
			t.Errorf("%s: err = %v, want ErrHubNotFound", name, err)
		}
	}
	if len(repo.hubs) != 0 {
		t.Fatalf("unknown hub stored: %d hubs", len(repo.hubs))
	}
}

func TestRecordNodeSeenTouchesHub(t *testing.T) {
	ctx := context.Background()
	svc := NewService(newMemRepo("hub-1", "hub-2"))
	if err := svc.RecordHeartbeat(ctx, "hub-1", t0); err != nil {
		t.Fatal(err)
	}
	if err := svc.RecordNodeSeen(ctx, "hub-1", "node-1", t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := svc.RecordNodeSeen(ctx, "hub-2", "node-1", t0); err != nil {
		t.Fatal(err)
	}

	got, err := svc.LastSeen(ctx, "hub-1")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(t0.Add(time.Minute)) {
		t.Fatalf("hub-1 last seen = %v, want node time", got)
	}
	hubs, _ := svc.ListHubs(ctx)
	if len(hubs) != 2 || len(hubs[0].Nodes()) != 1 || len(hubs[1].Nodes()) != 1 {
		t.Fatalf("want two hubs with one node each, got %d hubs", len(hubs))
	}
}

func TestInvalidIDsRejected(t *testing.T) {
	ctx := context.Background()
	repo := newMemRepo()
	svc := NewService(repo)
	checks := map[string]error{
		"heartbeat":     svc.RecordHeartbeat(ctx, "Bad Hub", t0),
		"node bad hub":  svc.RecordNodeSeen(ctx, "", "node-1", t0),
		"node bad node": svc.RecordNodeSeen(ctx, "hub-1", "node/1", t0),
		"last seen":     func() error { _, err := svc.LastSeen(ctx, "-x"); return err }(),
	}
	for name, err := range checks {
		if !errors.Is(err, domain.ErrInvalidID) {
			t.Errorf("%s: err = %v, want ErrInvalidID", name, err)
		}
	}
	if len(repo.hubs) != 0 {
		t.Fatalf("invalid input stored %d hubs", len(repo.hubs))
	}
}

func TestRepoErrorsWrapped(t *testing.T) {
	ctx := context.Background()
	repo := newMemRepo()
	repo.err = errors.New("db down")
	svc := NewService(repo)
	if err := svc.RecordHeartbeat(ctx, "hub-1", t0); !errors.Is(err, repo.err) {
		t.Fatalf("err = %v, want wrapped db error", err)
	}
	if _, err := svc.ListHubs(ctx); !errors.Is(err, repo.err) {
		t.Fatalf("err = %v, want wrapped db error", err)
	}
}

func TestAddHub(t *testing.T) {
	ctx := context.Background()
	const hub = "019b3000-0000-7000-8000-00000000d001"
	repo := newMemRepo()
	svc := NewService(repo)

	added, err := svc.AddHub(ctx, hub, testHome, t0)
	if err != nil || !added {
		t.Fatalf("first add = %v, %v; want added", added, err)
	}
	if got := repo.hubs[hub].HomeID(); got != testHome {
		t.Fatalf("home = %s", got)
	}
	added, err = svc.AddHub(ctx, hub, testHome, t0.Add(time.Hour))
	if err != nil || added {
		t.Fatalf("second add = %v, %v; want exists without error", added, err)
	}
	if !repo.hubs[hub].FirstSeen().Equal(t0) {
		t.Fatal("second add changed the stored hub")
	}
	if _, err := svc.AddHub(ctx, hub, otherHome, t0); !errors.Is(err, domain.ErrHubInOtherHome) {
		t.Fatalf("other home: err = %v", err)
	}
	if _, err := svc.AddHub(ctx, "019b3000-0000-7000-8000-00000000d002", "019b2a40-0000-7000-8000-000000000000", t0); !errors.Is(err, domain.ErrHomeNotFound) {
		t.Fatalf("unknown home: err = %v", err)
	}
}

func TestAddHubRejectsBadIDs(t *testing.T) {
	svc := NewService(newMemRepo())
	for _, c := range []struct{ hub, home string }{
		{"svc-backend", testHome},                              // service name, not a UUID
		{"hub-dev", testHome},                                  // M1 style id
		{"019b3000-0000-4000-8000-00000000d001", testHome},     // UUIDv4
		{"019B3000-0000-7000-8000-00000000D001", testHome},     // upper case
		{"019b3000-0000-7000-8000-00000000d001", "not-a-home"}, // bad home
		{"019b3000-0000-7000-8000-00000000d001", strings.ToUpper(testHome)},
	} {
		if _, err := svc.AddHub(context.Background(), c.hub, c.home, t0); !errors.Is(err, domain.ErrInvalidID) {
			t.Errorf("AddHub(%q, %q): err = %v, want ErrInvalidID", c.hub, c.home, err)
		}
	}
}
