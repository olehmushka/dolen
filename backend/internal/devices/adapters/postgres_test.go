package adapters

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/olehmushka/dolen/backend/internal/devices/domain"
	"github.com/olehmushka/dolen/backend/internal/platform"
)

var t0 = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

// newTestRepo starts a throwaway Postgres, applies the real migrations and
// returns a repository on it. It skips when Docker is not available.
func newTestRepo(t *testing.T) *PostgresHubRepository {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()

	ctr, err := postgres.Run(ctx, "postgres:19.0-alpine",
		postgres.WithDatabase("dolen_test"),
		postgres.WithUsername("test"),
		postgres.WithPassword("test-only"),
		postgres.BasicWaitStrategies(),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := platform.Migrate(ctx, pool, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	return NewPostgresHubRepository(pool)
}

func seen(at time.Time) func(*domain.Hub) error {
	return func(h *domain.Hub) error { h.Seen(at); return nil }
}

func TestPostgresHubRepository(t *testing.T) {
	repo := newTestRepo(t)
	ctx := context.Background()

	t.Run("unknown hub", func(t *testing.T) {
		if _, err := repo.GetHub(ctx, "nope"); !errors.Is(err, domain.ErrHubNotFound) {
			t.Fatalf("err = %v, want ErrHubNotFound", err)
		}
	})

	t.Run("auto-register and monotonic last-seen", func(t *testing.T) {
		for _, at := range []time.Time{t0, t0.Add(2 * time.Minute), t0.Add(time.Minute)} {
			if err := repo.UpdateHub(ctx, "hub-a", at, seen(at)); err != nil {
				t.Fatal(err)
			}
		}
		h, err := repo.GetHub(ctx, "hub-a")
		if err != nil {
			t.Fatal(err)
		}
		if !h.FirstSeen().Equal(t0) || !h.LastSeen().Equal(t0.Add(2*time.Minute)) {
			t.Fatalf("hub = first %v last %v", h.FirstSeen(), h.LastSeen())
		}
	})

	t.Run("nodes stored and updated", func(t *testing.T) {
		for _, step := range []struct {
			node domain.NodeID
			at   time.Time
		}{{"node-2", t0}, {"node-1", t0.Add(time.Minute)}, {"node-2", t0.Add(3 * time.Minute)}} {
			if err := repo.UpdateHub(ctx, "hub-b", step.at, func(h *domain.Hub) error {
				h.NodeSeen(step.node, step.at)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
		h, err := repo.GetHub(ctx, "hub-b")
		if err != nil {
			t.Fatal(err)
		}
		nodes := h.Nodes()
		if len(nodes) != 2 || nodes[0].ID != "node-1" || nodes[1].ID != "node-2" {
			t.Fatalf("nodes = %+v", nodes)
		}
		if !nodes[1].FirstSeen.Equal(t0) || !nodes[1].LastSeen.Equal(t0.Add(3*time.Minute)) {
			t.Fatalf("node-2 = %+v", nodes[1])
		}
		if !h.LastSeen().Equal(t0.Add(3 * time.Minute)) {
			t.Fatalf("hub last seen = %v", h.LastSeen())
		}
	})

	t.Run("failing fn rolls back", func(t *testing.T) {
		boom := errors.New("boom")
		err := repo.UpdateHub(ctx, "hub-rollback", t0, func(*domain.Hub) error { return boom })
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v, want boom", err)
		}
		if _, err := repo.GetHub(ctx, "hub-rollback"); !errors.Is(err, domain.ErrHubNotFound) {
			t.Fatalf("hub registered despite rollback: err = %v", err)
		}
	})

	t.Run("concurrent first heartbeats", func(t *testing.T) {
		const n = 20
		var wg sync.WaitGroup
		errs := make(chan error, n)
		for i := range n {
			wg.Go(func() {
				at := t0.Add(time.Duration(i) * time.Second)
				errs <- repo.UpdateHub(ctx, "hub-race", at, seen(at))
			})
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("concurrent update: %v", err)
			}
		}
		h, err := repo.GetHub(ctx, "hub-race")
		if err != nil {
			t.Fatal(err)
		}
		if want := t0.Add((n - 1) * time.Second); !h.LastSeen().Equal(want) {
			t.Fatalf("last seen = %v, want %v", h.LastSeen(), want)
		}
	})

	t.Run("list", func(t *testing.T) {
		hubs, err := repo.ListHubs(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var ids []domain.HubID
		for _, h := range hubs {
			ids = append(ids, h.ID())
		}
		want := []domain.HubID{"hub-a", "hub-b", "hub-race"}
		if len(ids) != len(want) {
			t.Fatalf("ids = %v, want %v", ids, want)
		}
		for i := range want {
			if ids[i] != want[i] {
				t.Fatalf("ids = %v, want %v", ids, want)
			}
		}
		if len(hubs[1].Nodes()) != 2 {
			t.Fatalf("hub-b nodes = %+v", hubs[1].Nodes())
		}
	})

	t.Run("schema rejects bad ids", func(t *testing.T) {
		if err := repo.UpdateHub(ctx, "Bad_Hub", t0, seen(t0)); err == nil {
			t.Fatal("database accepted an id outside the contract pattern")
		}
	})
}
