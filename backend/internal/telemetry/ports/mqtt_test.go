package ports

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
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
		{"tls without ca file", map[string]string{"MQTT_URL": "tls://broker:8883"}, "MQTT_CA_FILE"},
		{"cert files with mqtt url", map[string]string{"MQTT_CA_FILE": "/x"}, "tls://"},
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

// writeTLSFiles writes a self-signed CA and a client key pair that it signs,
// and returns their paths.
func writeTLSFiles(t *testing.T) (caFile, certFile, keyFile string) {
	t.Helper()
	dir := t.TempDir()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test root"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "svc-backend"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, caTmpl, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, typ string, der []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	return write("ca.crt", "CERTIFICATE", caDER), write("c.crt", "CERTIFICATE", leafDER), write("c.key", "PRIVATE KEY", keyDER)
}

func TestLoadMQTTConfigTLS(t *testing.T) {
	ca, crt, key := writeTLSFiles(t)
	tlsURL := "tls://mosquitto:8883"
	cases := []struct {
		name     string
		env      map[string]string
		wantErr  string
		wantCert bool
	}{
		{"mtls", map[string]string{"MQTT_URL": tlsURL, "MQTT_CA_FILE": ca, "MQTT_CERT_FILE": crt, "MQTT_KEY_FILE": key}, "", true},
		{"tls without client cert", map[string]string{"MQTT_URL": tlsURL, "MQTT_CA_FILE": ca}, "", false},
		{"cert without key", map[string]string{"MQTT_URL": tlsURL, "MQTT_CA_FILE": ca, "MQTT_CERT_FILE": crt}, "together", false},
		{"missing ca file", map[string]string{"MQTT_URL": tlsURL, "MQTT_CA_FILE": ca + ".nope"}, "MQTT_CA_FILE", false},
		{"ca file not pem", map[string]string{"MQTT_URL": tlsURL, "MQTT_CA_FILE": key}, "no PEM certificate", false},
		{"key does not match", map[string]string{"MQTT_URL": tlsURL, "MQTT_CA_FILE": ca, "MQTT_CERT_FILE": ca, "MQTT_KEY_FILE": key}, "MQTT_KEY_FILE", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg, err := loadMQTTConfig(env.Options{Environment: c.env})
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want it to mention %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			u, err := cfg.serverURL()
			if err != nil {
				t.Fatal(err)
			}
			tc, err := cfg.tlsConfig(u)
			if err != nil {
				t.Fatal(err)
			}
			if tc.MinVersion != tls.VersionTLS12 || tc.ServerName != "mosquitto" || tc.RootCAs == nil {
				t.Fatalf("tls config = min %x, server name %q, roots %v", tc.MinVersion, tc.ServerName, tc.RootCAs)
			}
			if got := len(tc.Certificates) == 1; got != c.wantCert {
				t.Fatalf("client certificate loaded = %v, want %v", got, c.wantCert)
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
