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
func newTestRepo(t *testing.T) (*PostgresHubRepository, *pgxpool.Pool) {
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
	return NewPostgresHubRepository(pool), pool
}

// addHub stores hub id first seen at t0 in the migration's default home, as
// pairing will (row F). It returns the home id.
func addHub(t *testing.T, pool *pgxpool.Pool, id string) string {
	t.Helper()
	var home string
	err := pool.QueryRow(context.Background(),
		`INSERT INTO hubs (id, home_id, first_seen_at, last_seen_at)
		 VALUES ($1, (SELECT id FROM homes ORDER BY id LIMIT 1), $2, $2) RETURNING home_id`, id, t0).Scan(&home)
	if err != nil {
		t.Fatalf("add hub %s: %v", id, err)
	}
	return home
}

func seen(at time.Time) func(*domain.Hub) error {
	return func(h *domain.Hub) error { h.Seen(at); return nil }
}

func TestPostgresHubRepository(t *testing.T) {
	repo, pool := newTestRepo(t)
	ctx := context.Background()
	for _, id := range []string{"hub-a", "hub-b", "hub-race", "hub-rollback"} {
		addHub(t, pool, id)
	}

	t.Run("unknown hub", func(t *testing.T) {
		if _, err := repo.GetHub(ctx, "nope"); !errors.Is(err, domain.ErrHubNotFound) {
			t.Fatalf("err = %v, want ErrHubNotFound", err)
		}
		// No auto-register since #51.
		if err := repo.UpdateHub(ctx, "nope", seen(t0)); !errors.Is(err, domain.ErrHubNotFound) {
			t.Fatalf("update: err = %v, want ErrHubNotFound", err)
		}
		if _, err := repo.GetHub(ctx, "nope"); !errors.Is(err, domain.ErrHubNotFound) {
			t.Fatalf("update registered the hub: err = %v", err)
		}
	})

	t.Run("monotonic last-seen and home", func(t *testing.T) {
		for _, at := range []time.Time{t0, t0.Add(2 * time.Minute), t0.Add(time.Minute)} {
			if err := repo.UpdateHub(ctx, "hub-a", seen(at)); err != nil {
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
		if h.HomeID() == "" {
			t.Fatal("hub has no home")
		}
	})

	t.Run("nodes stored and updated", func(t *testing.T) {
		for _, step := range []struct {
			node domain.NodeID
			at   time.Time
		}{{"node-2", t0}, {"node-1", t0.Add(time.Minute)}, {"node-2", t0.Add(3 * time.Minute)}} {
			if err := repo.UpdateHub(ctx, "hub-b", func(h *domain.Hub) error {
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
		var wrongHome int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM nodes n JOIN hubs h ON h.id = n.hub_id
			WHERE n.hub_id = 'hub-b' AND n.home_id <> h.home_id`).Scan(&wrongHome); err != nil || wrongHome != 0 {
			t.Fatalf("nodes outside their hub's home: %d (%v)", wrongHome, err)
		}
	})

	t.Run("failing fn rolls back", func(t *testing.T) {
		boom := errors.New("boom")
		err := repo.UpdateHub(ctx, "hub-rollback", func(h *domain.Hub) error {
			h.NodeSeen("node-1", t0.Add(time.Hour))
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v, want boom", err)
		}
		h, err := repo.GetHub(ctx, "hub-rollback")
		if err != nil {
			t.Fatal(err)
		}
		if !h.LastSeen().Equal(t0) || len(h.Nodes()) != 0 {
			t.Fatalf("change kept despite rollback: last %v, nodes %+v", h.LastSeen(), h.Nodes())
		}
	})

	t.Run("concurrent heartbeats", func(t *testing.T) {
		const n = 20
		var wg sync.WaitGroup
		errs := make(chan error, n)
		for i := range n {
			wg.Go(func() {
				at := t0.Add(time.Duration(i) * time.Second)
				errs <- repo.UpdateHub(ctx, "hub-race", seen(at))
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
		want := []domain.HubID{"hub-a", "hub-b", "hub-race", "hub-rollback"}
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
		_, err := pool.Exec(ctx, `INSERT INTO hubs (id, home_id, first_seen_at, last_seen_at)
			VALUES ('Bad_Hub', (SELECT id FROM homes LIMIT 1), now(), now())`)
		if err == nil {
			t.Fatal("database accepted an id outside the contract pattern")
		}
	})
}

func TestInsertHub(t *testing.T) {
	repo, pool := newTestRepo(t)
	ctx := context.Background()
	var home string
	if err := pool.QueryRow(ctx, `SELECT id FROM homes ORDER BY id LIMIT 1`).Scan(&home); err != nil {
		t.Fatal(err)
	}
	const id = domain.HubID("019b3000-0000-7000-8000-00000000d001")

	added, err := repo.InsertHub(ctx, domain.NewHub(id, home, t0))
	if err != nil || !added {
		t.Fatalf("insert = %v, %v; want added", added, err)
	}
	added, err = repo.InsertHub(ctx, domain.NewHub(id, home, t0.Add(time.Hour)))
	if err != nil || added {
		t.Fatalf("second insert = %v, %v; want not added", added, err)
	}
	h, err := repo.GetHub(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if h.HomeID() != home || !h.FirstSeen().Equal(t0) {
		t.Fatalf("stored hub = home %s, first seen %v", h.HomeID(), h.FirstSeen())
	}

	_, err = repo.InsertHub(ctx, domain.NewHub("019b3000-0000-7000-8000-00000000d002", "019b2a40-0000-7000-8000-000000000000", t0))
	if !errors.Is(err, domain.ErrHomeNotFound) {
		t.Fatalf("unknown home: err = %v", err)
	}
}
