package adapters

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/olehmushka/dolen/backend/internal/homes/app"
	"github.com/olehmushka/dolen/backend/internal/homes/domain"
	"github.com/olehmushka/dolen/backend/internal/platform"
)

// newTestService starts a throwaway Postgres, applies the real migrations
// and returns the homes service on the Postgres repository. It skips when
// Docker is not available.
func newTestService(t *testing.T) (*app.Service, *pgxpool.Pool) {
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
	return app.NewService(NewPostgresRepository(pool)), pool
}

func TestPostgresRepository(t *testing.T) {
	s, pool := newTestService(t)
	ctx := context.Background()

	// Four levels pass, the fifth is refused.
	var levels []domain.GroupID
	var parent domain.GroupID
	for i := range domain.MaxDepth {
		id, err := s.CreateGroup(ctx, parent)
		if err != nil {
			t.Fatalf("level %d: %v", i+1, err)
		}
		levels = append(levels, id)
		parent = id
	}
	if _, err := s.CreateGroup(ctx, parent); !errors.Is(err, domain.ErrTooDeep) {
		t.Fatalf("fifth level: err = %v, want ErrTooDeep", err)
	}

	// Cycles are refused by the real recursive queries.
	if err := s.SetGroupParent(ctx, levels[0], levels[2]); !errors.Is(err, domain.ErrCycle) {
		t.Fatalf("cycle: err = %v, want ErrCycle", err)
	}
	// A legal move: the leaf becomes a root, then goes under level 1.
	if err := s.SetGroupParent(ctx, levels[3], ""); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGroupParent(ctx, levels[3], levels[0]); err != nil {
		t.Fatal(err)
	}

	missing := domain.GroupID("019b2a40-1c2d-7e3f-8a4b-5c6d7e8f9a0b")
	if _, err := s.CreateGroup(ctx, missing); !errors.Is(err, domain.ErrGroupNotFound) {
		t.Fatalf("unknown parent: err = %v, want ErrGroupNotFound", err)
	}
	if _, err := s.CreateHome(ctx, missing); !errors.Is(err, domain.ErrGroupNotFound) {
		t.Fatalf("unknown group: err = %v, want ErrGroupNotFound", err)
	}

	home, err := s.CreateHome(ctx, levels[1])
	if err != nil {
		t.Fatal(err)
	}
	homes, err := s.ListHomes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// The migration's default home comes first.
	if len(homes) != 2 || homes[1].ID != home || homes[1].Group != levels[1] || homes[0].Group != "" {
		t.Fatalf("homes = %+v", homes)
	}
	var version int
	if err := pool.QueryRow(ctx, "SELECT uuid_extract_version($1::uuid)", string(home)).Scan(&version); err != nil || version != 7 {
		t.Fatalf("home id version = %d (%v), want 7", version, err)
	}
}
