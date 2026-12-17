package test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
	"github.com/testcontainers/testcontainers-go"

	"github.com/olehmushka/dolen/backend/internal/alerting"
	"github.com/olehmushka/dolen/backend/internal/devices"
	"github.com/olehmushka/dolen/backend/internal/telemetry"
)

// internetDownAfter is the test's ALERT_INTERNET_DOWN_AFTER; production
// uses 2m, the rule is the same.
const internetDownAfter = 2 * time.Second

type alertDTO struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	State      string     `json:"state"`
	HubID      string     `json:"hub_id"`
	NodeID     string     `json:"node_id"`
	Cause      string     `json:"cause"`
	OpenedAt   time.Time  `json:"opened_at"`
	ResolvedAt *time.Time `json:"resolved_at"`
}

// listAlerts calls the real GET /alerts handler over HTTP.
func listAlerts(t *testing.T, srv *httptest.Server, state string) []alertDTO {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/alerts?state="+state, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET /alerts: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /alerts?state=%s: status %d", state, resp.StatusCode)
	}
	var body struct {
		Alerts []alertDTO `json:"alerts"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode /alerts: %v", err)
	}
	return body.Alerts
}

func findAlert(alerts []alertDTO, kind string) (alertDTO, bool) {
	for _, a := range alerts {
		if a.Kind == kind && a.HubID == hubID {
			return a, true
		}
	}
	return alertDTO{}, false
}

// nowTS is a contract ts: UTC, millisecond precision. Results are ordered
// by it, so every check needs a fresh one.
func nowTS() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

func networkCheck(msgID, check, target string, ok bool) string {
	latency := "null" // required; null when the check failed
	if ok {
		latency = "12.5"
	}
	return `{"schema_version":"v0","kind":"network_check","hub_id":"` + hubID + `","ts":"` + nowTS() + `",` +
		`"msg_id":"` + msgID + `","check":"` + check + `","target":"` + target + `","ok":` + strconv.FormatBool(ok) + `,"latency_ms":` + latency + `}`
}

func powerOutage(msgID, state, startedAt, endedAt string) string {
	s := `{"schema_version":"v0","kind":"power_outage","hub_id":"` + hubID + `","ts":"` + nowTS() + `",` +
		`"msg_id":"` + msgID + `","node_id":"node-1","state":"` + state + `","started_at":"` + startedAt + `"`
	if endedAt != "" {
		s += `,"ended_at":"` + endedAt + `"`
	}
	return s + "}"
}

// keepHubHeard publishes a heartbeat every 300 ms until test cleanup, as the
// agent does, so the hub_silent rule stays out of the way.
func keepHubHeard(t *testing.T, pub *autopaho.ConnectionManager) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	t.Cleanup(func() { cancel(); wg.Wait() })
	topic := "dolen/v0/" + hubID + "/heartbeat"
	wg.Go(func() {
		tick := time.NewTicker(300 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				// An error here only means the test is ending.
				_, _ = pub.Publish(ctx, &paho.Publish{Topic: topic, QoS: 1, Payload: []byte(heartbeat(msgID()))})
			}
		}
	})
}

// TestAlertingEndToEnd is M1's integration test MQTT → Postgres → alert:
// real Mosquitto and Postgres, the full backend fx graph, alerts read over
// the real HTTP handler. It covers the internet-down rule with its
// threshold and recovery, and a power outage opened and resolved by the
// node's events, with a replayed event that must not reopen it.
func TestAlertingEndToEnd(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	dsn := startPostgres(t)
	broker := startMosquitto(t)

	b := startBackend(t, dsn, broker, map[string]string{
		"ALERT_INTERNET_DOWN_AFTER": internetDownAfter.String(),
		"ALERT_EVAL_INTERVAL":       "250ms",
	}, devices.Module, telemetry.Module, alerting.Module)
	srv := httptest.NewServer(b.Mux)
	t.Cleanup(srv.Close)

	pub := newPublisher(t, broker)
	awaitIngest(t, pub, b.Pool)
	keepHubHeard(t, pub)
	checkTopic := "dolen/v0/" + hubID + "/network/check"

	// stored waits until msgID is in table, so the backend has handled it.
	stored := func(t *testing.T, table, msgID string) {
		t.Helper()
		waitFor(t, table+" "+msgID, 30*time.Second, func() bool {
			return count(t, b.Pool, "SELECT count(*) FROM "+table+" WHERE msg_id = $1", msgID) == 1
		})
	}

	t.Run("internet down opens after the threshold and resolves on recovery", func(t *testing.T) {
		failedAt := time.Now()
		first := newMsgID(t)
		publish(t, pub, checkTopic, networkCheck(first, "ping", "1.1.1.1", false))
		publish(t, pub, checkTopic, networkCheck(newMsgID(t), "dns", "example.com", false))
		stored(t, "network_checks", first)
		if a, ok := findAlert(listAlerts(t, srv, "open"), "internet_down"); ok {
			t.Fatalf("alert open before the threshold: %+v", a)
		}

		// Keep failing, as the agent does every interval, until it opens.
		var open alertDTO
		waitFor(t, "internet_down alert", 20*time.Second, func() bool {
			publish(t, pub, checkTopic, networkCheck(newMsgID(t), "ping", "1.1.1.1", false))
			publish(t, pub, checkTopic, networkCheck(newMsgID(t), "dns", "example.com", false))
			var ok bool
			open, ok = findAlert(listAlerts(t, srv, "open"), "internet_down")
			return ok
		})
		if took := time.Since(failedAt); took < internetDownAfter {
			t.Errorf("alert opened after %s, before the %s threshold", took, internetDownAfter)
		}
		if open.Cause != "checks_failing" || open.ResolvedAt != nil || open.State != "open" {
			t.Errorf("open alert = %+v, want cause checks_failing, state open", open)
		}

		// One target ok again resolves it.
		publish(t, pub, checkTopic, networkCheck(newMsgID(t), "ping", "1.1.1.1", true))
		waitFor(t, "internet_down resolved", 20*time.Second, func() bool {
			_, stillOpen := findAlert(listAlerts(t, srv, "open"), "internet_down")
			return !stillOpen
		})
		res, ok := findAlert(listAlerts(t, srv, "resolved"), "internet_down")
		if !ok || res.ID != open.ID || res.ResolvedAt == nil || res.State != "resolved" {
			t.Fatalf("resolved alert = %+v (found %v), want id %s with resolved_at", res, ok, open.ID)
		}
		if n := count(t, b.Pool, "SELECT count(*) FROM alerts WHERE kind = 'internet_down' AND hub_id = $1", hubID); n != 1 {
			t.Errorf("internet_down rows = %d, want 1", n)
		}
	})

	t.Run("power outage opens on started and resolves on ended", func(t *testing.T) {
		startedAt := time.Now().UTC().Add(-2 * time.Second).Truncate(time.Second)
		endedAt := startedAt.Add(time.Second)
		startedID := newMsgID(t)
		started := powerOutage(startedID, "started", startedAt.Format(time.RFC3339), "")
		outageTopic := "dolen/v0/" + hubID + "/power/node-1/outage"

		publish(t, pub, outageTopic, started)
		stored(t, "power_outages", startedID)
		var open alertDTO
		waitFor(t, "power_outage alert", 10*time.Second, func() bool {
			var ok bool
			open, ok = findAlert(listAlerts(t, srv, "open"), "power_outage")
			return ok
		})
		if open.NodeID != "node-1" || !open.OpenedAt.Equal(startedAt) {
			t.Errorf("open power alert = %+v, want node-1 opened at %s", open, startedAt)
		}

		endedID := newMsgID(t)
		publish(t, pub, outageTopic,
			powerOutage(endedID, "ended", startedAt.Format(time.RFC3339), endedAt.Format(time.RFC3339)))
		stored(t, "power_outages", endedID)

		// A redelivered started (same msg_id, as after an agent buffer
		// replay) is a duplicate and must not reopen the alert.
		publish(t, pub, outageTopic, started)
		sentinel := newMsgID(t)
		publish(t, pub, "dolen/v0/"+hubID+"/heartbeat", heartbeat(sentinel))
		stored(t, "heartbeats", sentinel)

		if a, ok := findAlert(listAlerts(t, srv, "open"), "power_outage"); ok {
			t.Fatalf("power alert still or again open: %+v", a)
		}
		res, ok := findAlert(listAlerts(t, srv, "resolved"), "power_outage")
		if !ok || res.ID != open.ID || res.ResolvedAt == nil || !res.ResolvedAt.Equal(endedAt) {
			t.Fatalf("resolved power alert = %+v (found %v), want id %s resolved at %s", res, ok, open.ID, endedAt)
		}
		checks := []struct {
			name, query string
			want        int
		}{
			{"outage rows", "SELECT count(*) FROM power_outages WHERE hub_id = $1", 2},
			{"power alert rows", "SELECT count(*) FROM alerts WHERE kind = 'power_outage' AND hub_id = $1", 1},
			{"open alerts", "SELECT count(*) FROM alerts WHERE hub_id = $1 AND resolved_at IS NULL", 0},
		}
		for _, c := range checks {
			if got := count(t, b.Pool, c.query, hubID); got != c.want {
				t.Errorf("%s: %d, want %d", c.name, got, c.want)
			}
		}
	})
}
