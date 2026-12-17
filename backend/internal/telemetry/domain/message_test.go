package domain

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var recv = time.Date(2026, 12, 16, 10, 0, 5, 0, time.UTC)

// examplesDir is the shared contract's examples, so Go drift from api/v0
// fails CI (ADR 0003).
const examplesDir = "../../../../api/v0/examples"

// exampleTopic maps an examples folder to a topic that matches the hub and
// node ids used across api/v0/examples.
var exampleTopic = map[string]string{
	"heartbeat":     "dolen/v0/hub-7f3a9c/heartbeat",
	"network-check": "dolen/v0/hub-7f3a9c/network/check",
	"power-reading": "dolen/v0/hub-7f3a9c/power/node-01/reading",
	"power-outage":  "dolen/v0/hub-7f3a9c/power/node-01/outage",
}

func TestContractExamples(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(examplesDir, "*", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("no examples under %s", examplesDir)
	}
	for _, f := range files {
		folder := filepath.Base(filepath.Dir(f))
		name := filepath.Base(f)
		t.Run(folder+"/"+name, func(t *testing.T) {
			topic, ok := exampleTopic[folder]
			if !ok {
				t.Fatalf("no topic for examples folder %q; add it to exampleTopic", folder)
			}
			payload, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			_, err = Parse(topic, payload, recv)
			switch {
			case strings.HasPrefix(name, "valid-") && err != nil:
				t.Fatalf("valid example rejected: %v", err)
			case strings.HasPrefix(name, "invalid-") && err == nil:
				t.Fatal("invalid example accepted")
			case strings.HasPrefix(name, "invalid-") && !errors.Is(err, ErrInvalidMessage):
				t.Fatalf("err = %v, want ErrInvalidMessage", err)
			}
		})
	}
}

const hbTopic = "dolen/v0/hub-7f3a9c/heartbeat"

func hb(extra string) []byte {
	return []byte(`{"schema_version":"v0","kind":"heartbeat","hub_id":"hub-7f3a9c","ts":"2026-12-16T10:00:00.123Z",` +
		`"msg_id":"019b2a3c-4d5e-7f60-8a1b-2c3d4e5f6a70","agent_version":"0.1.0","uptime_s":3600` + extra + `}`)
}

func TestParseHeartbeat(t *testing.T) {
	m, err := Parse(hbTopic, hb(`,"buffered":2`), recv.In(time.FixedZone("x", 3600)))
	if err != nil {
		t.Fatal(err)
	}
	h, ok := m.(*Heartbeat)
	if !ok {
		t.Fatalf("got %T", m)
	}
	want := time.Date(2026, 12, 16, 10, 0, 0, 123e6, time.UTC)
	if h.HubID != "hub-7f3a9c" || !h.TS.Equal(want) || h.UptimeS != 3600 || *h.Buffered != 2 {
		t.Fatalf("heartbeat = %+v", h)
	}
	if h.ReceivedAt != recv || h.ReceivedAt.Location() != time.UTC {
		t.Fatalf("received at = %v, want %v in UTC", h.ReceivedAt, recv)
	}
	if h.Kind() != KindHeartbeat || h.Meta().MsgID != "019b2a3c-4d5e-7f60-8a1b-2c3d4e5f6a70" {
		t.Fatalf("kind %q meta %+v", h.Kind(), h.Meta())
	}
}

func TestParseNetworkCheckNullLatency(t *testing.T) {
	p := `{"schema_version":"v0","kind":"network_check","hub_id":"hub-a","ts":"2026-12-16T10:00:00Z",` +
		`"msg_id":"019b2a3c-4d5e-7f60-8a1b-2c3d4e5f6a71","check":"dns","target":"example.com","ok":false,"latency_ms":null,"error":"timeout"}`
	m, err := Parse("dolen/v0/hub-a/network/check", []byte(p), recv)
	if err != nil {
		t.Fatal(err)
	}
	c := m.(*NetworkCheck)
	if c.OK || c.LatencyMS != nil || c.Error != "timeout" || c.Check != "dns" {
		t.Fatalf("check = %+v", c)
	}
}

func TestParseRejects(t *testing.T) {
	big := hb(`,"pad":"` + strings.Repeat("x", MaxPayloadBytes) + `"`)
	nc := func(latency string) []byte {
		return []byte(`{"schema_version":"v0","kind":"network_check","hub_id":"hub-a","ts":"2026-12-16T10:00:00Z",` +
			`"msg_id":"019b2a3c-4d5e-7f60-8a1b-2c3d4e5f6a71","check":"ping","target":"1.1.1.1","ok":true` + latency + `}`)
	}
	outage := func(fields string) []byte {
		return []byte(`{"schema_version":"v0","kind":"power_outage","hub_id":"hub-a","ts":"2026-12-16T10:00:00Z",` +
			`"msg_id":"019b2a3c-4d5e-7f60-8a1b-2c3d4e5f6a72","node_id":"n1"` + fields + `}`)
	}
	cases := []struct {
		name, topic string
		payload     []byte
	}{
		{"not json", hbTopic, []byte("hello")},
		{"json array", hbTopic, []byte("[1,2]")},
		{"trailing object", hbTopic, append(hb(""), []byte(" {}")...)},
		{"empty", hbTopic, nil},
		{"too large", hbTopic, big},
		{"not utf-8", hbTopic, append(hb("")[:20], 0xff, '}')},
		{"wrong topic root", "other/v0/hub-7f3a9c/heartbeat", hb("")},
		{"wrong topic version", "dolen/v1/hub-7f3a9c/heartbeat", hb("")},
		{"bad topic hub", "dolen/v0/HUB/heartbeat", hb("")},
		{"unknown topic", "dolen/v0/hub-7f3a9c/heartbeat/extra", hb("")},
		{"wildcard-ish topic", "dolen/v0/+/heartbeat", hb("")},
		{"hub mismatch", "dolen/v0/hub-other/heartbeat", hb("")},
		{"kind mismatch", "dolen/v0/hub-7f3a9c/network/check", hb("")},
		{"negative uptime", hbTopic, []byte(strings.Replace(string(hb("")), `"uptime_s":3600`, `"uptime_s":-1`, 1))},
		{"fractional uptime", hbTopic, []byte(strings.Replace(string(hb("")), `"uptime_s":3600`, `"uptime_s":1.5`, 1))},
		{"string uptime", hbTopic, []byte(strings.Replace(string(hb("")), `"uptime_s":3600`, `"uptime_s":"3600"`, 1))},
		{"negative buffered", hbTopic, hb(`,"buffered":-3`)},
		{"NUL in string", hbTopic, []byte(strings.Replace(string(hb("")), `"0.1.0"`, `"0.1\u0000"`, 1))},
		{"latency missing", "dolen/v0/hub-a/network/check", nc("")},
		{"latency negative", "dolen/v0/hub-a/network/check", nc(`,"latency_ms":-1`)},
		{"latency string", "dolen/v0/hub-a/network/check", nc(`,"latency_ms":"1"`)},
		{"node mismatch", "dolen/v0/hub-a/power/n2/outage", outage(`,"state":"started","started_at":"2026-12-16T09:00:00Z"`)},
		{"bad state", "dolen/v0/hub-a/power/n1/outage", outage(`,"state":"maybe","started_at":"2026-12-16T09:00:00Z"`)},
		{"ended before started", "dolen/v0/hub-a/power/n1/outage",
			outage(`,"state":"ended","started_at":"2026-12-16T09:00:00Z","ended_at":"2026-12-16T08:00:00Z"`)},
		{"msg_id uuid v4", hbTopic, []byte(strings.Replace(string(hb("")), `-7f60-`, `-4f60-`, 1))},
		{"msg_id bad variant", hbTopic, []byte(strings.Replace(string(hb("")), `-8a1b-`, `-ca1b-`, 1))},
		{"impossible date", "dolen/v0/hub-a/power/n1/outage", outage(`,"state":"started","started_at":"2026-02-30T09:00:00Z"`)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, err := Parse(c.topic, c.payload, recv)
			if !errors.Is(err, ErrInvalidMessage) {
				t.Fatalf("Parse = %v, %v; want ErrInvalidMessage", m, err)
			}
		})
	}
}

func TestParseTopicLongSlashes(t *testing.T) {
	if _, err := ParseTopic("dolen/v0/hub/" + strings.Repeat("/", 100000)); !errors.Is(err, ErrInvalidMessage) {
		t.Fatalf("err = %v", err)
	}
}

func TestRecorded(t *testing.T) {
	for _, m := range []Message{&Heartbeat{}, &NetworkCheck{}, &PowerReading{}, &PowerOutage{}} {
		if e := Recorded(m); e == nil || e.Message() != m {
			t.Fatalf("Recorded(%T) = %v", m, e)
		}
	}
}
