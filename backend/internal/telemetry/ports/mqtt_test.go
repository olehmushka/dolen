package ports

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/caarlos0/env/v11"

	"github.com/olehmushka/dolen/backend/internal/telemetry/app"
	"github.com/olehmushka/dolen/backend/internal/telemetry/domain"
)

func TestLoadMQTTConfig(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{"defaults", nil, ""},
		{"tls", map[string]string{"MQTT_URL": "tls://broker:8883"}, ""},
		{"bad scheme", map[string]string{"MQTT_URL": "http://broker"}, "scheme"},
		{"no host", map[string]string{"MQTT_URL": "mqtt://"}, "no host"},
		{"credentials in url", map[string]string{"MQTT_URL": "mqtt://u:secret@broker:1883"}, "credentials"},
		{"bad client id", map[string]string{"MQTT_CLIENT_ID": "a/b"}, "MQTT_CLIENT_ID"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, err := loadMQTTConfig(env.Options{Environment: c.env})
			if c.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				if cfg.ClientID != "dolen-backend" {
					t.Fatalf("client id = %q", cfg.ClientID)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("err = %v, want it to mention %q", err, c.wantErr)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatal("error leaks the password")
			}
		})
	}
}

type fakeIngester struct {
	errs  []error // returned in order; nil once exhausted
	calls int
	panic bool
}

func (f *fakeIngester) Ingest(context.Context, string, []byte, time.Time) (app.Outcome, error) {
	f.calls++
	if f.panic {
		panic("boom")
	}
	if f.calls <= len(f.errs) {
		return 0, f.errs[f.calls-1]
	}
	return app.Stored, nil
}

func newTestSubscriber(f *fakeIngester) (*Subscriber, *bytes.Buffer) {
	var buf bytes.Buffer
	s := NewSubscriber(f, slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	s.delays = []time.Duration{time.Millisecond, time.Millisecond}
	return s, &buf
}

func TestHandleDropsInvalidOnceAndHidesPayload(t *testing.T) {
	f := &fakeIngester{errs: []error{fmt.Errorf("%w: kind does not match topic", domain.ErrInvalidMessage)}}
	s, logs := newTestSubscriber(f)
	s.Handle("dolen/v0/hub/heartbeat", []byte(`{"secret-payload":1}`))
	if f.calls != 1 {
		t.Fatalf("calls = %d, want 1 (no retry for invalid input)", f.calls)
	}
	out := logs.String()
	if !strings.Contains(out, "telemetry message dropped") || strings.Contains(out, "secret-payload") {
		t.Fatalf("log = %s", out)
	}
}

func TestHandleDropsUnknownHubOnceAndHidesPayload(t *testing.T) {
	f := &fakeIngester{errs: []error{fmt.Errorf("find home of hub hub-x: %w", app.ErrUnknownHub)}}
	s, logs := newTestSubscriber(f)
	s.Handle("dolen/v0/hub-x/heartbeat", []byte(`{"secret-payload":1}`))
	if f.calls != 1 {
		t.Fatalf("calls = %d, want 1 (no retry for an unknown hub)", f.calls)
	}
	out := logs.String()
	if !strings.Contains(out, "unknown hub") || strings.Contains(out, "secret-payload") {
		t.Fatalf("log = %s", out)
	}
}

func TestHandleRetriesStorageErrors(t *testing.T) {
	f := &fakeIngester{errs: []error{errors.New("db down"), errors.New("db down")}}
	s, logs := newTestSubscriber(f)
	s.Handle("t", nil)
	if f.calls != 3 || strings.Contains(logs.String(), "lost") {
		t.Fatalf("calls = %d, log = %s", f.calls, logs)
	}
}

func TestHandleGivesUpAfterRetries(t *testing.T) {
	down := errors.New("db down")
	f := &fakeIngester{errs: []error{down, down, down, down}}
	s, logs := newTestSubscriber(f)
	s.Handle("t", nil)
	if f.calls != 3 || !strings.Contains(logs.String(), "telemetry message lost") {
		t.Fatalf("calls = %d, log = %s", f.calls, logs)
	}
}

func TestHandleStopsRetryingOnShutdown(t *testing.T) {
	down := errors.New("db down")
	f := &fakeIngester{errs: []error{down, down, down}}
	s, _ := newTestSubscriber(f)
	s.delays = []time.Duration{time.Hour, time.Hour}
	s.cancel()
	s.Handle("t", nil)
	if f.calls != 1 {
		t.Fatalf("calls = %d, want 1", f.calls)
	}
}

func TestHandleRecoversPanics(t *testing.T) {
	s, logs := newTestSubscriber(&fakeIngester{panic: true})
	s.Handle("t", nil) // must not panic
	if !strings.Contains(logs.String(), "panicked") {
		t.Fatalf("log = %s", logs)
	}
}

func TestSafeTopic(t *testing.T) {
	long := strings.Repeat("a", 500)
	if got := safeTopic(long); len(got) != maxLoggedTopic+3 {
		t.Fatalf("len = %d", len(got))
	}
	if got := safeTopic("a\xffb"); got != "a?b" {
		t.Fatalf("got %q", got)
	}
}
