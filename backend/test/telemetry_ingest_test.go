package test

import (
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"

	"github.com/olehmushka/dolen/backend/internal/devices"
	"github.com/olehmushka/dolen/backend/internal/telemetry"
)

// TestTelemetryIngest publishes to Mosquitto and checks Postgres: valid
// messages are stored once per msg_id, invalid ones are dropped and the
// service keeps ingesting, and devices last-seen moves.
func TestTelemetryIngest(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	dsn := startPostgres(t)
	broker := startMosquitto(t)

	b := startBackend(t, dsn, broker, nil, devices.Module, telemetry.Module)
	pool := b.Pool

	pub := newPublisher(t, broker)
	hbTopic := "dolen/v0/" + hubID + "/heartbeat"
	awaitIngest(t, pub, pool)

	// Invalid input first: none of it may stop the messages after it.
	publish(t, pub, hbTopic, "not json at all")
	publish(t, pub, hbTopic, `{"schema_version":"v0","kind":"heartbeat"}`)
	publish(t, pub, hbTopic, heartbeat("NOT-A-UUID"))
	// Hub B, a known hub, may publish only on its own topics (ACL), but its
	// payload claims hub A. The backend must drop it (checklist D2).
	seedHub(t, pool, hubBID)
	spoof := newMsgID(t)
	hubB := newClient(t, broker, broker.PKI.ClientTLS(broker.PKI.Issue(hubBID)), "dolen-it-hub-b")
	publish(t, hubB, "dolen/v0/"+hubBID+"/heartbeat", heartbeat(spoof)) // hub mismatch
	publish(t, pub, hbTopic, `{"pad":"`+strings.Repeat("x", 8192)+`"}`) // oversize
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
		{"no row for mismatched hub", "SELECT count(*) FROM heartbeats WHERE hub_id <> $1 OR msg_id = $2", []any{hubID, spoof}, 0},
		{"hub last-seen moved", "SELECT count(*) FROM hubs WHERE id = $1 AND last_seen_at > first_seen_at", []any{hubID}, 1},
		{"messages in the hub's home", "SELECT count(*) FROM heartbeats WHERE hub_id = $1 AND home_id <> $2", []any{hubID, b.HomeID}, 0},
		{"node registered by devices", "SELECT count(*) FROM nodes WHERE hub_id = $1 AND id = 'node-1'", []any{hubID}, 1},
	}
	for _, c := range checks {
		if got := count(t, pool, c.query, c.args...); got != c.want {
			t.Errorf("%s: count = %d, want %d", c.name, got, c.want)
		}
	}
}
