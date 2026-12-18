// Package ports holds the telemetry context's inbound adapters: the MQTT
// subscriber that feeds the ingest use case.
package ports

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"
	"go.uber.org/fx"

	"github.com/olehmushka/dolen/backend/internal/telemetry/app"
	"github.com/olehmushka/dolen/backend/internal/telemetry/domain"
)

// MQTTConfig is read from environment variables. Password is a credential:
// never log it or the whole struct.
//
// With mTLS (ADR 0007) the URL is tls://, CAFile holds the only root the
// backend trusts for the broker, and CertFile and KeyFile hold the backend's
// own certificate (common name svc-backend), which the broker's ACL reads.
type MQTTConfig struct {
	URL      string `env:"MQTT_URL" envDefault:"mqtt://127.0.0.1:1883"`
	User     string `env:"MQTT_USER"`
	Password string `env:"MQTT_PASSWORD"`
	ClientID string `env:"MQTT_CLIENT_ID" envDefault:"dolen-backend"`
	CAFile   string `env:"MQTT_CA_FILE"`
	CertFile string `env:"MQTT_CERT_FILE"`
	KeyFile  string `env:"MQTT_KEY_FILE"`
}

var clientIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// LoadMQTTConfig reads MQTTConfig from the process environment.
func LoadMQTTConfig() (MQTTConfig, error) {
	return loadMQTTConfig(env.Options{})
}

func loadMQTTConfig(opts env.Options) (MQTTConfig, error) {
	cfg, err := env.ParseAsWithOptions[MQTTConfig](opts)
	if err != nil {
		return MQTTConfig{}, fmt.Errorf("load mqtt config: %w", err)
	}
	u, err := cfg.serverURL()
	if err != nil {
		return MQTTConfig{}, fmt.Errorf("load mqtt config: %w", err)
	}
	if _, err := cfg.tlsConfig(u); err != nil {
		return MQTTConfig{}, fmt.Errorf("load mqtt config: %w", err)
	}
	if !clientIDPattern.MatchString(cfg.ClientID) {
		return MQTTConfig{}, errors.New("load mqtt config: MQTT_CLIENT_ID must be 1 to 64 letters, digits or dashes")
	}
	return cfg, nil
}

// serverURL parses URL. Credentials belong in MQTT_USER and MQTT_PASSWORD,
// so a URL with user info is refused (it would also end up in logs).
func (c MQTTConfig) serverURL() (*url.URL, error) {
	u, err := url.Parse(c.URL)
	if err != nil {
		return nil, errors.New("MQTT_URL is not a URL")
	}
	switch {
	case u.Scheme != "mqtt" && u.Scheme != "tls":
		return nil, errors.New("MQTT_URL scheme must be mqtt or tls")
	case u.Host == "":
		return nil, errors.New("MQTT_URL has no host")
	case u.User != nil:
		return nil, errors.New("MQTT_URL must not hold credentials; use MQTT_USER and MQTT_PASSWORD")
	}
	return u, nil
}

// tlsConfig builds the client TLS config for a tls:// URL, or returns nil
// for mqtt://. A tls:// URL needs MQTT_CA_FILE: the backend trusts only the
// Dolen root for the broker, never the system roots. The client certificate
// is optional here, but the broker requires one.
func (c MQTTConfig) tlsConfig(u *url.URL) (*tls.Config, error) {
	if u.Scheme != "tls" {
		if c.CAFile != "" || c.CertFile != "" || c.KeyFile != "" {
			return nil, errors.New("MQTT_CA_FILE, MQTT_CERT_FILE and MQTT_KEY_FILE need a tls:// MQTT_URL")
		}
		return nil, nil
	}
	if c.CAFile == "" {
		return nil, errors.New("a tls:// MQTT_URL needs MQTT_CA_FILE")
	}
	if (c.CertFile == "") != (c.KeyFile == "") {
		return nil, errors.New("set MQTT_CERT_FILE and MQTT_KEY_FILE together")
	}
	pem, err := os.ReadFile(c.CAFile)
	if err != nil {
		return nil, fmt.Errorf("read MQTT_CA_FILE: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, errors.New("MQTT_CA_FILE holds no PEM certificate")
	}
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    roots,
		ServerName: u.Hostname(),
	}
	if c.CertFile != "" {
		// The error names the file but never shows key material.
		pair, err := tls.LoadX509KeyPair(c.CertFile, c.KeyFile)
		if err != nil {
			return nil, fmt.Errorf("load MQTT_CERT_FILE and MQTT_KEY_FILE: %w", err)
		}
		cfg.Certificates = []tls.Certificate{pair}
	}
	return cfg, nil
}

const (
	// sessionExpiry keeps the broker session, so QoS 1 messages queue while
	// the backend restarts. Mosquitto persists them (ADR 0002).
	sessionExpiry = uint32(time.Hour / time.Second)
	keepAlive     = 30 // seconds
	// ingestTimeout bounds one attempt to store a message.
	ingestTimeout = 5 * time.Second
	// maxLoggedTopic caps how much of an untrusted topic reaches the logs.
	maxLoggedTopic = 128
)

// retryDelays are the waits between attempts when storing fails. After the
// last one the message is logged as lost and acknowledged (M1 limit).
var retryDelays = []time.Duration{200 * time.Millisecond, time.Second, 3 * time.Second}

// Ingester is the use case the subscriber feeds; *app.Service implements it.
type Ingester interface {
	Ingest(ctx context.Context, topic string, payload []byte, receivedAt time.Time) (app.Outcome, error)
}

// Subscriber receives every v0 message and hands it to the ingest use case,
// one at a time. paho acknowledges a QoS 1 message only after the handler
// returns, so a message is acknowledged after it is stored or dropped.
type Subscriber struct {
	svc    Ingester
	log    *slog.Logger
	now    func() time.Time
	delays []time.Duration

	ctx    context.Context // cancelled on stop; bounds ingest and retries
	cancel context.CancelFunc
}

// NewSubscriber builds a subscriber that is not connected yet.
func NewSubscriber(svc Ingester, log *slog.Logger) *Subscriber {
	ctx, cancel := context.WithCancel(context.Background())
	return &Subscriber{svc: svc, log: log, now: time.Now, delays: retryDelays, ctx: ctx, cancel: cancel}
}

// RegisterMQTT connects the subscriber at fx start and disconnects at stop.
// Start does not wait for the broker: autopaho keeps retrying in the
// background, and the agent's buffer covers the gap.
func RegisterMQTT(lc fx.Lifecycle, cfg MQTTConfig, svc *app.Service, log *slog.Logger) {
	s := NewSubscriber(svc, log)
	var cm *autopaho.ConnectionManager
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			u, err := cfg.serverURL()
			if err != nil {
				return err
			}
			tc, err := cfg.tlsConfig(u)
			if err != nil {
				return err
			}
			cc := s.clientConfig(cfg, u)
			cc.TlsCfg = tc
			cm, err = autopaho.NewConnection(s.ctx, cc)
			if err != nil {
				return fmt.Errorf("start mqtt client: %w", err)
			}
			log.Info("mqtt subscriber starting", "host", u.Host, "client_id", cfg.ClientID,
				"filter", domain.SubscribeFilter, "tls", tc != nil, "client_cert", tc != nil && len(tc.Certificates) > 0)
			return nil
		},
		OnStop: func(ctx context.Context) error {
			defer s.cancel()
			if cm == nil {
				return nil
			}
			if err := cm.Disconnect(ctx); err != nil && !errors.Is(err, autopaho.ConnectionDownError) {
				return fmt.Errorf("disconnect mqtt: %w", err)
			}
			return nil
		},
	})
}

func (s *Subscriber) clientConfig(cfg MQTTConfig, u *url.URL) autopaho.ClientConfig {
	c := autopaho.ClientConfig{
		ServerUrls:                    []*url.URL{u},
		KeepAlive:                     keepAlive,
		CleanStartOnInitialConnection: false,
		SessionExpiryInterval:         sessionExpiry,
		ReconnectBackoff:              autopaho.NewExponentialBackoff(500*time.Millisecond, 30*time.Second, 2*time.Second, 2),
		ConnectTimeout:                10 * time.Second,
		OnConnectionUp: func(cm *autopaho.ConnectionManager, _ *paho.Connack) {
			s.log.Info("mqtt connected")
			go s.subscribe(cm) // must not block
		},
		OnConnectionDown: func() bool {
			s.log.Warn("mqtt connection lost, reconnecting")
			return true
		},
		OnConnectError: func(err error) {
			s.log.Warn("mqtt connect failed", "err", err)
		},
		ClientConfig: paho.ClientConfig{
			ClientID:          cfg.ClientID,
			OnPublishReceived: []func(paho.PublishReceived) (bool, error){s.onPublish},
			OnClientError: func(err error) {
				s.log.Warn("mqtt client error", "err", err)
			},
			OnServerDisconnect: func(d *paho.Disconnect) {
				s.log.Warn("mqtt server disconnected", "reason_code", d.ReasonCode)
			},
		},
	}
	if cfg.User != "" {
		c.ConnectUsername = cfg.User
		c.ConnectPassword = []byte(cfg.Password)
	}
	return c
}

func (s *Subscriber) subscribe(cm *autopaho.ConnectionManager) {
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	if _, err := cm.Subscribe(ctx, &paho.Subscribe{
		Subscriptions: []paho.SubscribeOptions{{Topic: domain.SubscribeFilter, QoS: 1}},
	}); err != nil {
		// The next reconnect subscribes again.
		s.log.Error("mqtt subscribe failed", "filter", domain.SubscribeFilter, "err", err)
		return
	}
	s.log.Info("mqtt subscribed", "filter", domain.SubscribeFilter)
}

func (s *Subscriber) onPublish(pr paho.PublishReceived) (bool, error) {
	s.Handle(pr.Packet.Topic, pr.Packet.Payload)
	return true, nil
}

// Handle ingests one message. It never panics and never returns an error:
// invalid messages are logged and dropped, storage failures are retried
// and then logged as lost.
func (s *Subscriber) Handle(topic string, payload []byte) {
	received := s.now()
	defer func() {
		// MQTT input is untrusted: a bug in parsing must not stop the service.
		if r := recover(); r != nil {
			s.log.Error("telemetry handler panicked; message dropped",
				"topic", safeTopic(topic), "bytes", len(payload), "panic", fmt.Sprint(r))
		}
	}()
	for attempt := 0; ; attempt++ {
		out, err := s.ingestOnce(topic, payload, received)
		switch {
		case err == nil:
			s.log.Debug("telemetry message ingested", "topic", safeTopic(topic), "outcome", out.String())
			return
		case errors.Is(err, app.ErrUnknownHub):
			// No hub with a home: ADR 0006 drops the message. The payload is
			// never logged; the topic names the hub.
			s.log.Warn("telemetry message dropped",
				"topic", safeTopic(topic), "bytes", len(payload), "reason", "unknown hub")
			return
		case errors.Is(err, domain.ErrInvalidMessage):
			// The reason never echoes input; the payload is never logged.
			s.log.Warn("telemetry message dropped",
				"topic", safeTopic(topic), "bytes", len(payload), "reason", err.Error())
			return
		case attempt >= len(s.delays) || s.ctx.Err() != nil:
			s.log.Error("telemetry message lost: storing failed",
				"topic", safeTopic(topic), "attempts", attempt+1, "err", err)
			return
		}
		s.log.Warn("telemetry store failed, retrying", "topic", safeTopic(topic), "attempt", attempt+1, "err", err)
		select {
		case <-s.ctx.Done():
		case <-time.After(s.delays[attempt]):
		}
	}
}

func (s *Subscriber) ingestOnce(topic string, payload []byte, received time.Time) (app.Outcome, error) {
	ctx, cancel := context.WithTimeout(s.ctx, ingestTimeout)
	defer cancel()
	return s.svc.Ingest(ctx, topic, payload, received)
}

// safeTopic makes an untrusted topic fit for a log line: valid UTF-8 and
// at most maxLoggedTopic bytes. slog escapes control characters.
func safeTopic(t string) string {
	if len(t) > maxLoggedTopic {
		t = t[:maxLoggedTopic] + "..."
	}
	return strings.ToValidUTF8(t, "?")
}
