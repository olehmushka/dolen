// Package test holds integration tests that run the real fx app against
// throwaway Postgres and Mosquitto containers. They skip without Docker.
package test

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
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

	"github.com/olehmushka/dolen/backend/internal/devices"
	"github.com/olehmushka/dolen/backend/internal/platform"
	"github.com/olehmushka/dolen/backend/internal/telemetry"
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

// newMsgID returns a random lowercase UUID with the v7 version and variant
// bits, which is all the contract checks (ADR 0005).
func newMsgID(t *testing.T) string {
	t.Helper()
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	b[6] = b[6]&0x0f | 0x70
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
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

// TestTelemetryIngest publishes to Mosquitto and checks Postgres: valid
// messages are stored once per msg_id, invalid ones are dropped and the
// service keeps ingesting, and devices last-seen moves.
func TestTelemetryIngest(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	dsn := startPostgres(t)
	broker := startMosquitto(t)

	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("HTTP_ADDR", "127.0.0.1:0")
	t.Setenv("LOG_FORMAT", "text")
	t.Setenv("LOG_LEVEL", "warn")
	t.Setenv("MQTT_URL", broker)
	t.Setenv("MQTT_USER", mqttUser)
	t.Setenv("MQTT_PASSWORD", mqttPass)
	t.Setenv("MQTT_CLIENT_ID", "dolen-it-backend")

	var pool *pgxpool.Pool
	app := fxtest.New(t,
		fx.NopLogger,
		platform.Module,
		devices.Module,
		telemetry.Module,
		fx.Populate(&pool),
	)
	app.RequireStart()
	t.Cleanup(app.RequireStop)

	pub := newPublisher(t, broker)
	hbTopic := "dolen/v0/" + hubID + "/heartbeat"

	// The backend subscribes in the background; probe until a message lands.
	waitFor(t, "backend to ingest a probe heartbeat", time.Minute, func() bool {
		id := newMsgID(t)
		publish(t, pub, hbTopic, heartbeat(id))
		time.Sleep(300 * time.Millisecond)
		return count(t, pool, "SELECT count(*) FROM heartbeats WHERE msg_id = $1", id) == 1
	})

	// Invalid input first: none of it may stop the messages after it.
	publish(t, pub, hbTopic, "not json at all")
	publish(t, pub, hbTopic, `{"schema_version":"v0","kind":"heartbeat"}`)
	publish(t, pub, hbTopic, heartbeat("NOT-A-UUID"))
	publish(t, pub, "dolen/v0/hub-other/heartbeat", heartbeat(newMsgID(t))) // hub mismatch
	publish(t, pub, hbTopic, `{"pad":"`+strings.Repeat("x", 8192)+`"}`)     // oversize
	publish(t, pub, "dolen/v0/"+hubID+"/unknown", "{}")

	// The same msg_id twice: stored once.
	dup := newMsgID(t)
	publish(t, pub, hbTopic, heartbeat(dup))
	publish(t, pub, hbTopic, heartbeat(dup))

	reading := newMsgID(t)
	publish(t, pub, "dolen/v0/"+hubID+"/power/node-1/reading",
		`{"schema_version":"v0","kind":"power_reading","hub_id":"`+hubID+`","ts":"2026-12-16T10:00:00Z",`+
			`"msg_id":"`+reading+`","node_id":"node-1","mains_present":false,"power_w":0}`)
	outage := newMsgID(t)
	publish(t, pub, "dolen/v0/"+hubID+"/power/node-1/outage",
		`{"schema_version":"v0","kind":"power_outage","hub_id":"`+hubID+`","ts":"2026-12-16T10:00:00Z",`+
			`"msg_id":"`+outage+`","node_id":"node-1","state":"started","started_at":"2026-12-16T09:59:30Z"}`)

	// Messages are handled in order, so once the last one is stored every
	// earlier one has been handled.
	sentinel := newMsgID(t)
	publish(t, pub, hbTopic, heartbeat(sentinel))
	waitFor(t, "sentinel heartbeat", 30*time.Second, func() bool {
		return count(t, pool, "SELECT count(*) FROM heartbeats WHERE msg_id = $1", sentinel) == 1
	})

	checks := []struct {
		name  string
		query string
		args  []any
		want  int
	}{
		{"duplicate stored once", "SELECT count(*) FROM heartbeats WHERE msg_id = $1", []any{dup}, 1},
		{"reading stored", "SELECT count(*) FROM power_readings WHERE msg_id = $1 AND NOT mains_present", []any{reading}, 1},
		{"outage stored", "SELECT count(*) FROM power_outages WHERE msg_id = $1 AND state = 'started'", []any{outage}, 1},
		{"no row for mismatched hub", "SELECT count(*) FROM heartbeats WHERE hub_id <> $1", []any{hubID}, 0},
		{"hub registered by devices", "SELECT count(*) FROM hubs WHERE id = $1", []any{hubID}, 1},
		{"node registered by devices", "SELECT count(*) FROM nodes WHERE hub_id = $1 AND id = 'node-1'", []any{hubID}, 1},
	}
	for _, c := range checks {
		if got := count(t, pool, c.query, c.args...); got != c.want {
			t.Errorf("%s: count = %d, want %d", c.name, got, c.want)
		}
	}
}
