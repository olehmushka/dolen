package test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/testcontainers/testcontainers-go"

	"github.com/olehmushka/dolen/backend/internal/devices"
	"github.com/olehmushka/dolen/backend/internal/homes"
	"github.com/olehmushka/dolen/backend/internal/platform"
	"github.com/olehmushka/dolen/backend/internal/telemetry"
	"github.com/olehmushka/dolen/backend/migrations"
)

var uuidV7Line = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\n$`)

// telemetryTables are every table that stores messages; constants, never input.
var telemetryTables = []string{"heartbeats", "network_checks", "power_readings", "power_outages"}

// TestUnknownHubDropped: a message from a hub with no home is not stored,
// and the hub is not registered (ADR 0006).
func TestUnknownHubDropped(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	dsn := startPostgres(t)
	broker := startMosquitto(t)
	b := startBackend(t, dsn, broker, nil, devices.Module, telemetry.Module)
	pub := newPublisher(t, broker)
	awaitIngest(t, pub, b.Pool)

	// The stranger has a valid certificate but no home: it was never added.
	const stranger = "019b3000-0000-7000-8000-0000000000ff"
	spub := newClient(t, broker, broker.PKI.ClientTLS(broker.PKI.Issue(stranger)), "dolen-it-stranger")
	publish(t, spub, "dolen/v0/"+stranger+"/heartbeat",
		strings.ReplaceAll(heartbeat(newMsgID(t)), hubID, stranger))
	publish(t, spub, "dolen/v0/"+stranger+"/power/node-1/reading",
		`{"schema_version":"v0","kind":"power_reading","hub_id":"`+stranger+`","ts":"2026-12-16T10:00:00Z",`+
			`"msg_id":"`+newMsgID(t)+`","node_id":"node-1","mains_present":true,"power_w":10}`)

	// Messages are handled in order: once the sentinel is stored, the
	// stranger's messages have been handled.
	sentinel := newMsgID(t)
	publish(t, pub, "dolen/v0/"+hubID+"/heartbeat", heartbeat(sentinel))
	waitFor(t, "sentinel heartbeat", 30*time.Second, func() bool {
		return count(t, b.Pool, "SELECT count(*) FROM heartbeats WHERE msg_id = $1", sentinel) == 1
	})

	for _, table := range append([]string{"hubs"}, telemetryTables...) {
		col := "hub_id"
		if table == "hubs" {
			col = "id"
		}
		if n := count(t, b.Pool, "SELECT count(*) FROM "+table+" WHERE "+col+" = $1", stranger); n != 0 {
			t.Errorf("%s: %d rows for a hub with no home", table, n)
		}
	}
	if n := count(t, b.Pool, "SELECT count(*) FROM nodes WHERE hub_id = $1", stranger); n != 0 {
		t.Errorf("nodes: %d rows for a hub with no home", n)
	}
}

// TestHomesMigrationOnM1Data runs the homes migration on a database with M1
// rows: every old row gets the one default home.
func TestHomesMigrationOnM1Data(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, startPostgres(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 5); err != nil { // the M1 schema
		t.Fatal(err)
	}

	m1 := []string{
		`INSERT INTO hubs VALUES ('hub-old', now(), now())`,
		`INSERT INTO nodes VALUES ('hub-old', 'node-1', now(), now())`,
		`INSERT INTO heartbeats VALUES ('` + msgID() + `', 'hub-old', now(), now(), '0.1.0', 60, NULL)`,
		`INSERT INTO network_checks VALUES ('` + msgID() + `', 'hub-old', now(), now(), 'ping', '1.1.1.1', true, 3.5, NULL)`,
		`INSERT INTO power_readings VALUES ('` + msgID() + `', 'hub-old', 'node-1', now(), now(), true, 100, NULL, NULL)`,
		`INSERT INTO power_outages VALUES ('` + msgID() + `', 'hub-old', 'node-1', now(), now(), 'started', now(), NULL)`,
		// A hub that sent telemetry but has no hubs row: it still gets the home.
		`INSERT INTO heartbeats VALUES ('` + msgID() + `', 'hub-gone', now(), now(), '0.1.0', 60, NULL)`,
		`INSERT INTO alerts (kind, hub_id, opened_at) VALUES ('internet_down', 'hub-old', now())`,
	}
	for _, q := range m1 {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	if err := platform.Migrate(ctx, pool, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}

	if n := count(t, pool, "SELECT count(*) FROM homes"); n != 1 {
		t.Fatalf("homes = %d, want 1", n)
	}
	var home string
	if err := pool.QueryRow(ctx, "SELECT id FROM homes").Scan(&home); err != nil {
		t.Fatal(err)
	}
	for _, table := range append([]string{"hubs", "nodes", "alerts"}, telemetryTables...) {
		total := count(t, pool, "SELECT count(*) FROM "+table)
		mine := count(t, pool, "SELECT count(*) FROM "+table+" WHERE home_id = $1", home)
		if total == 0 || mine != total {
			t.Errorf("%s: %d of %d rows in the default home", table, mine, total)
		}
	}
	// NOT NULL holds after the migration.
	if _, err := pool.Exec(ctx, `INSERT INTO hubs (id, first_seen_at, last_seen_at) VALUES ('hub-new', now(), now())`); err == nil {
		t.Fatal("hub without home_id accepted")
	}
	// The down migration works and the up migration can run again.
	if _, err := p.Down(ctx); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// TestDolenctl runs the admin commands as dolenctl does, against a migrated
// database.
func TestDolenctl(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx := context.Background()
	dsn := startPostgres(t)
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := platform.Migrate(ctx, pool, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", dsn)

	run := func(t *testing.T, wantCode int, args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		if code := platform.RunCLI(args, &out, &errOut, platform.CLIModule, homes.Module, devices.CoreModule); code != wantCode {
			t.Fatalf("dolenctl %v: exit %d, want %d; stderr: %s", args, code, wantCode, errOut.String())
		}
		return out.String()
	}

	home := run(t, 0, "create-home")
	if !uuidV7Line.MatchString(home) {
		t.Fatalf("create-home printed %q, want one UUIDv7 line", home)
	}
	home = strings.TrimSpace(home)
	if n := count(t, pool, "SELECT count(*) FROM homes WHERE id = $1 AND group_id IS NULL", home); n != 1 {
		t.Fatalf("home %s not in homes", home)
	}

	root := strings.TrimSpace(run(t, 0, "create-group"))
	child := run(t, 0, "create-group", "--parent", root)
	if !uuidV7Line.MatchString(child) {
		t.Fatalf("create-group printed %q", child)
	}
	child = strings.TrimSpace(child)
	if n := count(t, pool, "SELECT count(*) FROM home_groups WHERE id = $1 AND parent_id = $2", child, root); n != 1 {
		t.Fatal("child group not under its parent")
	}
	grouped := strings.TrimSpace(run(t, 0, "create-home", "--group", child))

	list := run(t, 0, "list-homes")
	for _, want := range []string{home + "\t-\n", grouped + "\t" + child + "\n"} {
		if !strings.Contains(list, want) {
			t.Errorf("list-homes = %q, want a line %q", list, want)
		}
	}

	// add-hub puts a hub in a home, as `make up` does for the simulator.
	const devHub = "019b3000-0000-7000-8000-00000000d001"
	for range 2 { // the second run changes nothing
		if out := run(t, 0, "add-hub", "--home", home, devHub); out != devHub+"\n" {
			t.Fatalf("add-hub printed %q", out)
		}
	}
	if n := count(t, pool, "SELECT count(*) FROM hubs WHERE id = $1 AND home_id = $2", devHub, home); n != 1 {
		t.Fatal("add-hub did not store the hub in its home")
	}

	// Errors: nothing on stdout.
	for _, c := range []struct {
		code int
		args []string
	}{
		{2, nil},
		{2, []string{"no-such-command"}},
		{2, []string{"create-home", "--group", "not-a-uuid"}},
		{2, []string{"create-home", "extra"}},
		{1, []string{"create-home", "--group", "019b2a40-1c2d-7e3f-8a4b-5c6d7e8f9a0b"}},                                    // unknown group
		{2, []string{"add-hub", devHub}},                                                                                   // no --home
		{2, []string{"add-hub", "--home", home, "svc-backend"}},                                                            // not a UUIDv7
		{1, []string{"add-hub", "--home", grouped, devHub}},                                                                // hub in another home
		{1, []string{"add-hub", "--home", "019b2a40-1c2d-7e3f-8a4b-5c6d7e8f9a0b", "019b3000-0000-7000-8000-00000000d002"}}, // unknown home
	} {
		if out := run(t, c.code, c.args...); out != "" {
			t.Errorf("dolenctl %v printed %q on stdout", c.args, out)
		}
	}
	if n := count(t, pool, "SELECT count(*) FROM homes"); n != 3 { // default + 2
		t.Fatalf("homes = %d, want 3", n)
	}
}
