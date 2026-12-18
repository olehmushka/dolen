package adapters

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/olehmushka/dolen/backend/internal/platform"
	"github.com/olehmushka/dolen/backend/internal/telemetry/domain"
)

var recv = time.Date(2026, 12, 16, 10, 0, 5, 0, time.UTC)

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

// example parses a valid contract example, so the adapter stores exactly
// what the domain accepts.
// The message gets home, as ingest assigns it.
func example(t *testing.T, home, folder, topic string, name string) domain.Message {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("../../../../api/v0/examples", folder, name))
	if err != nil {
		t.Fatal(err)
	}
	m, err := domain.Parse(topic, b, recv)
	if err != nil {
		t.Fatal(err)
	}
	m.AssignHome(home)
	return m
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

func count(t *testing.T, pool *pgxpool.Pool, table, msgID string) int {
	t.Helper()
	var n int
	// table comes from the test's own constants, never from input.
	if err := pool.QueryRow(context.Background(),
		"SELECT count(*) FROM "+table+" WHERE msg_id = $1", msgID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPostgresRepositoryStoresEachMsgIDOnce(t *testing.T) {
	pool := newTestPool(t)
	repo := NewPostgresRepository(pool)
	ctx := context.Background()
	home := defaultHome(t, pool)

	cases := []struct {
		table string
		msg   domain.Message
	}{
		{"heartbeats", example(t, home, "heartbeat", "dolen/v0/hub-7f3a9c/heartbeat", "valid-basic.json")},
		{"network_checks", example(t, home, "network-check", "dolen/v0/hub-7f3a9c/network/check", "valid-dns-failed.json")},
		{"network_checks", example(t, home, "network-check", "dolen/v0/hub-7f3a9c/network/check", "valid-ping-ok.json")},
		{"power_readings", example(t, home, "power-reading", "dolen/v0/hub-7f3a9c/power/node-01/reading", "valid-mains-on.json")},
		{"power_outages", example(t, home, "power-outage", "dolen/v0/hub-7f3a9c/power/node-01/outage", "valid-started.json")},
		{"power_outages", example(t, home, "power-outage", "dolen/v0/hub-7f3a9c/power/node-01/outage", "valid-ended.json")},
	}
	for _, c := range cases {
		id := c.msg.Meta().MsgID
		t.Run(c.table+"/"+id, func(t *testing.T) {
			for i, want := range []bool{true, false, false} {
				stored, err := repo.Save(ctx, c.msg)
				if err != nil {
					t.Fatal(err)
				}
				if stored != want {
					t.Fatalf("save %d: stored = %v, want %v", i, stored, want)
				}
			}
			if n := count(t, pool, c.table, id); n != 1 {
				t.Fatalf("rows = %d, want 1", n)
			}
			var got string
			// table comes from the test's own constants, never from input.
			if err := pool.QueryRow(ctx, "SELECT home_id FROM "+c.table+" WHERE msg_id = $1", id).Scan(&got); err != nil || got != home {
				t.Fatalf("home_id = %q (%v), want %q", got, err, home)
			}
		})
	}

	t.Run("no home refused", func(t *testing.T) {
		m := example(t, "", "heartbeat", "dolen/v0/hub-7f3a9c/heartbeat", "valid-basic.json")
		if _, err := repo.Save(ctx, m); err == nil {
			t.Fatal("stored a message with no home")
		}
	})
}

func TestPostgresRepositoryConcurrentDuplicates(t *testing.T) {
	pool := newTestPool(t)
	repo := NewPostgresRepository(pool)
	home := defaultHome(t, pool)
	m := example(t, home, "heartbeat", "dolen/v0/hub-7f3a9c/heartbeat", "valid-basic.json")

	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		stored int
		errs   []string
	)
	for range 8 {
		wg.Go(func() {
			ok, err := repo.Save(context.Background(), m)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err.Error())
			}
			if ok {
				stored++
			}
		})
	}
	wg.Wait()
	if len(errs) > 0 || stored != 1 {
		t.Fatalf("stored = %d, errs = %s", stored, strings.Join(errs, "; "))
	}
	if n := count(t, pool, "heartbeats", m.Meta().MsgID); n != 1 {
		t.Fatalf("rows = %d, want 1", n)
	}
}
