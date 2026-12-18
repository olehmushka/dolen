// Package test holds integration tests that run the real fx app against
// throwaway Postgres and Mosquitto containers. They skip without Docker;
// `make e2e` runs them and fails instead.
package test

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"

	"github.com/olehmushka/dolen/backend/internal/platform"
)

const (
	mqttUser = "test"
	mqttPass = "test-only"
	hubID    = "hub-it"
)

// startPostgres returns a DSN for a throwaway database.
func startPostgres(t *testing.T) string {
	t.Helper()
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
	return dsn
}

// startMosquitto runs the broker with the compose stack's own config and
// entrypoint, so password auth is tested as deployed. Returns an mqtt:// URL.
func startMosquitto(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	dir, err := filepath.Abs("../../deploy/compose/mosquitto")
	if err != nil {
		t.Fatal(err)
	}
	ctr, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:      "eclipse-mosquitto:2.1.4-alpine",
			Entrypoint: []string{"/bin/sh", "/dolen/entrypoint.sh"},
			Env:        map[string]string{"MQTT_USER": mqttUser, "MQTT_PASSWORD": mqttPass},
			Files: []testcontainers.ContainerFile{
				{HostFilePath: filepath.Join(dir, "mosquitto.conf"), ContainerFilePath: "/mosquitto/config/mosquitto.conf", FileMode: 0o644},
				{HostFilePath: filepath.Join(dir, "entrypoint.sh"), ContainerFilePath: "/dolen/entrypoint.sh", FileMode: 0o755},
			},
			ExposedPorts: []string{"1883/tcp"},
			WaitingFor:   wait.ForListeningPort("1883/tcp").WithStartupTimeout(time.Minute),
		},
		Started: true,
	})
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start mosquitto: %v", err)
	}
	ep, err := ctr.PortEndpoint(ctx, "1883/tcp", "mqtt")
	if err != nil {
		t.Fatal(err)
	}
	return ep
}

func newPublisher(t *testing.T, brokerURL string) *autopaho.ConnectionManager {
	t.Helper()
	u, err := url.Parse(brokerURL)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cm, err := autopaho.NewConnection(ctx, autopaho.ClientConfig{
		ServerUrls:                    []*url.URL{u},
		KeepAlive:                     30,
		CleanStartOnInitialConnection: true,
		ConnectUsername:               mqttUser,
		ConnectPassword:               []byte(mqttPass),
		ClientConfig:                  paho.ClientConfig{ClientID: "dolen-it-publisher"},
	})
	if err != nil {
		t.Fatal(err)
	}
	actx, acancel := context.WithTimeout(ctx, 30*time.Second)
	defer acancel()
	if err := cm.AwaitConnection(actx); err != nil {
		t.Fatalf("publisher connect: %v", err)
	}
	return cm
}

func publish(t *testing.T, cm *autopaho.ConnectionManager, topic, payload string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := cm.Publish(ctx, &paho.Publish{Topic: topic, QoS: 1, Payload: []byte(payload)}); err != nil {
		t.Fatalf("publish %s: %v", topic, err)
	}
}

// msgID returns a random lowercase UUID with the v7 version and variant
// bits, which is all the contract checks (ADR 0005). crypto/rand.Read
// never fails on supported platforms.
func msgID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x70
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// newMsgID is msgID for call sites that read better with t.
func newMsgID(t *testing.T) string {
	t.Helper()
	return msgID()
}

func heartbeat(msgID string) string {
	return `{"schema_version":"v0","kind":"heartbeat","hub_id":"` + hubID + `","ts":"2026-12-16T10:00:00Z",` +
		`"msg_id":"` + msgID + `","agent_version":"0.1.0","uptime_s":60,"future_field":"ignored"}`
}

func count(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// waitFor polls cond until it holds or the deadline passes.
func waitFor(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// backend is a started fx app with the handles the tests inspect. HomeID
// is the home of the test hub hubID.
type backend struct {
	Pool   *pgxpool.Pool
	Mux    *http.ServeMux
	HomeID string
}

// seedHub stores hub id in a new home, as pairing will (row F): since #51 a
// hub never registers itself. It returns the home id.
func seedHub(t *testing.T, pool *pgxpool.Pool, id string) string {
	t.Helper()
	var home string
	err := pool.QueryRow(context.Background(), `
		WITH h AS (INSERT INTO homes DEFAULT VALUES RETURNING id)
		INSERT INTO hubs (id, home_id, first_seen_at, last_seen_at)
		SELECT $1, h.id, now(), now() FROM h RETURNING home_id`, id).Scan(&home)
	if err != nil {
		t.Fatalf("seed hub %s: %v", id, err)
	}
	return home
}

// startBackend boots platform plus the given context modules against the
// containers, with the env every test needs and env on top, and seeds the
// test hub hubID in its own home. The app stops at test cleanup.
func startBackend(t *testing.T, dsn, broker string, env map[string]string, modules ...fx.Option) backend {
	t.Helper()
	base := map[string]string{
		"DATABASE_URL":   dsn,
		"HTTP_ADDR":      "127.0.0.1:0",
		"LOG_FORMAT":     "text",
		"LOG_LEVEL":      "warn",
		"MQTT_URL":       broker,
		"MQTT_USER":      mqttUser,
		"MQTT_PASSWORD":  mqttPass,
		"MQTT_CLIENT_ID": "dolen-it-backend",
	}
	for k, v := range env {
		base[k] = v
	}
	for k, v := range base {
		t.Setenv(k, v)
	}

	var b backend
	opts := append([]fx.Option{fx.NopLogger, platform.Module}, modules...)
	opts = append(opts, fx.Populate(&b.Pool, &b.Mux))
	app := fxtest.New(t, opts...)
	app.RequireStart()
	t.Cleanup(app.RequireStop)
	b.HomeID = seedHub(t, b.Pool, hubID)
	return b
}

// awaitIngest publishes probe heartbeats until the backend stores one: it
// subscribes in the background after start.
func awaitIngest(t *testing.T, pub *autopaho.ConnectionManager, pool *pgxpool.Pool) {
	t.Helper()
	waitFor(t, "backend to ingest a probe heartbeat", time.Minute, func() bool {
		id := newMsgID(t)
		publish(t, pub, "dolen/v0/"+hubID+"/heartbeat", heartbeat(id))
		time.Sleep(300 * time.Millisecond)
		return count(t, pool, "SELECT count(*) FROM heartbeats WHERE msg_id = $1", id) == 1
	})
}
