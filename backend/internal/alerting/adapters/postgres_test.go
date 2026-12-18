package adapters

import (
	"context"
	"io"
	"log/slog"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/olehmushka/dolen/backend/internal/alerting/domain"
	"github.com/olehmushka/dolen/backend/internal/platform"
)

// uuidV7 is the shape of ids from Postgres uuidv7() (ADR 0005).
var uuidV7 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

var t0 = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

// newTestPool starts a throwaway Postgres with the real migrations. It skips
// when Docker is not available.
func newTestPool(t *testing.T) *pgxpool.Pool {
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
	return pool
}

// defaultHome returns the home that the homes migration creates.
func defaultHome(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var id string
	if err := pool.QueryRow(context.Background(), "SELECT id FROM homes ORDER BY id LIMIT 1").Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPostgresRepositoryLifecycle(t *testing.T) {
	pool := newTestPool(t)
	repo := NewPostgresRepository(pool)
	home := defaultHome(t, pool)
	ctx := context.Background()

	inet := domain.NewInternetDown(home, "hub-1", domain.CauseChecksFailing, t0)
	power := domain.NewPowerOutage(home, "hub-1", "node-01", t0.Add(time.Minute))
	for i, want := range []bool{true, false} {
		for _, a := range []domain.Alert{inet, power} {
			opened, err := repo.Open(ctx, a)
			if err != nil {
				t.Fatal(err)
			}
			if opened != want {
				t.Fatalf("open %d %s: opened = %v, want %v", i, a.Kind, opened, want)
			}
		}
	}

	open, err := repo.List(ctx, domain.StateOpen, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 2 || open[0].Kind != domain.KindInternetDown || open[0].Cause != domain.CauseChecksFailing ||
		!open[0].OpenedAt.Equal(t0) || open[1].NodeID != "node-01" {
		t.Fatalf("open = %+v", open)
	}
	for _, a := range open {
		if !uuidV7.MatchString(a.ID) {
			t.Fatalf("alert id %q is not a UUIDv7", a.ID)
		}
		if a.HomeID != home {
			t.Fatalf("alert home = %q, want %q", a.HomeID, home)
		}
	}
	if open[0].ID == open[1].ID {
		t.Fatalf("duplicate alert ids %q", open[0].ID)
	}

	// Resolving before opened_at is clamped; a second resolve finds nothing.
	for i, want := range []bool{true, false} {
		resolved, err := repo.Resolve(ctx, domain.KindPowerOutage, "hub-1", "node-01", t0)
		if err != nil {
			t.Fatal(err)
		}
		if resolved != want {
			t.Fatalf("resolve %d: %v, want %v", i, resolved, want)
		}
	}
	resolved, err := repo.List(ctx, domain.StateResolved, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved) != 1 || resolved[0].ResolvedAt == nil || !resolved[0].ResolvedAt.Equal(power.OpenedAt) {
		t.Fatalf("resolved = %+v", resolved)
	}

	// The same node can open a new alert once the old one is resolved.
	if opened, err := repo.Open(ctx, power); err != nil || !opened {
		t.Fatalf("reopen: %v %v", opened, err)
	}
	if open, _ := repo.List(ctx, domain.StateOpen, 1); len(open) != 1 {
		t.Fatalf("limit 1 returned %d", len(open))
	}
}

func TestPostgresRepositoryConcurrentOpen(t *testing.T) {
	pool := newTestPool(t)
	repo := NewPostgresRepository(pool)
	home := defaultHome(t, pool)
	a := domain.NewInternetDown(home, "hub-1", domain.CauseHubSilent, t0)
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		opened int
	)
	for range 8 {
		wg.Go(func() {
			ok, err := repo.Open(context.Background(), a)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if ok {
				opened++
			}
		})
	}
	wg.Wait()
	if opened != 1 {
		t.Fatalf("opened = %d, want 1", opened)
	}
}

func TestPostgresRepositoryRejectsBadIDs(t *testing.T) {
	pool := newTestPool(t)
	repo := NewPostgresRepository(pool)
	home := defaultHome(t, pool)
	if _, err := repo.Open(context.Background(), domain.NewInternetDown(home, "Hub 1", domain.CauseHubSilent, t0)); err == nil {
		t.Fatal("want check constraint error for an invalid hub id")
	}
}
