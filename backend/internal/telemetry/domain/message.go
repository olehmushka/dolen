package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxPayloadBytes caps a message before it is decoded. The largest valid v0
// message is well under 1 KiB.
const MaxPayloadBytes = 4096

var (
	// msgIDPattern is msg_id from the envelope schema: a lowercase UUIDv7
	// (ADR 0005).
	msgIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	// utcPattern is utcTimestamp from the envelope schema.
	utcPattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?Z$`)
)

// Envelope holds the fields every message carries, plus the time the backend
// received it. TS is the producer's clock and may drift; ReceivedAt is ours.
// HomeID is not in the payload: ingest sets it from the hub's home before it
// stores the message (ADR 0006).
type Envelope struct {
	HubID      string
	HomeID     string
	MsgID      string
	TS         time.Time
	ReceivedAt time.Time
}

// Message is one validated v0 message: *Heartbeat, *NetworkCheck,
// *PowerReading or *PowerOutage.
type Message interface {
	Kind() Kind
	Meta() Envelope
	// AssignHome sets the home that owns the message.
	AssignHome(homeID string)
}

// Heartbeat is published by the hub agent at a fixed interval.
type Heartbeat struct {
	Envelope
	AgentVersion string
	UptimeS      int64
	Buffered     *int64
}

// NetworkCheck is the result of one ping or DNS check by the hub agent.
type NetworkCheck struct {
	Envelope
	Check     string // "ping" or "dns"
	Target    string
	OK        bool
	LatencyMS *float64 // nil when the check failed
	Error     string
}

// PowerReading is one measurement from a power node.
type PowerReading struct {
	Envelope
	NodeID       string
	MainsPresent bool
	PowerW       float64
	CurrentA     *float64
	VoltageV     *float64
}

// Outage states.
const (
	OutageStarted = "started"
	OutageEnded   = "ended"
)

// PowerOutage reports mains lost (started) or back (ended) at a power node.
type PowerOutage struct {
	Envelope
	NodeID    string
	State     string
	StartedAt time.Time
	EndedAt   *time.Time // set when State is "ended"
}

func (*Heartbeat) Kind() Kind    { return KindHeartbeat }
func (*NetworkCheck) Kind() Kind { return KindNetworkCheck }
func (*PowerReading) Kind() Kind { return KindPowerReading }
func (*PowerOutage) Kind() Kind  { return KindPowerOutage }

func (m *Envelope) Meta() Envelope { return *m }

// AssignHome implements Message.
func (m *Envelope) AssignHome(homeID string) { m.HomeID = homeID }

// wire is the JSON shape of every v0 message. Pointers tell a missing field
// from a zero value. Unknown fields are ignored, as the contract requires.
type wire struct {
	SchemaVersion *string `json:"schema_version"`
	Kind          *string `json:"kind"`
	HubID         *string `json:"hub_id"`
	TS            *string `json:"ts"`
	MsgID         *string `json:"msg_id"`

	AgentVersion *string `json:"agent_version"`
	UptimeS      *int64  `json:"uptime_s"`
	Buffered     *int64  `json:"buffered"`

	Check     *string         `json:"check"`
	Target    *string         `json:"target"`
	OK        *bool           `json:"ok"`
	LatencyMS json.RawMessage `json:"latency_ms"` // required, may be null
	Error     *string         `json:"error"`

	NodeID       *string  `json:"node_id"`
	MainsPresent *bool    `json:"mains_present"`
	PowerW       *float64 `json:"power_w"`
	CurrentA     *float64 `json:"current_a"`
	VoltageV     *float64 `json:"voltage_v"`

	State     *string `json:"state"`
	StartedAt *string `json:"started_at"`
	EndedAt   *string `json:"ended_at"`
}

// Parse validates an MQTT message against the v0 contract and returns it
// typed. Every failure wraps ErrInvalidMessage.
func Parse(topic string, payload []byte, receivedAt time.Time) (Message, error) {
	t, err := ParseTopic(topic)
	if err != nil {
		return nil, err
	}
	if len(payload) > MaxPayloadBytes {
		return nil, invalid("payload too large")
	}
	if !utf8.Valid(payload) {
		return nil, invalid("payload is not UTF-8")
	}
	var w wire
	if err := decode(payload, &w); err != nil {
		return nil, err
	}
	env, err := w.envelope(t, receivedAt)
	if err != nil {
		return nil, err
	}
	switch t.Kind {
	case KindHeartbeat:
		return w.heartbeat(env)
	case KindNetworkCheck:
		return w.networkCheck(env)
	case KindPowerReading:
		return w.powerReading(env, t)
	case KindPowerOutage:
		return w.powerOutage(env, t)
	}
	return nil, invalid("unknown kind")
}

func decode(payload []byte, w *wire) error {
	dec := json.NewDecoder(bytes.NewReader(payload))
	if err := dec.Decode(w); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			return invalid("wrong JSON type for a field")
		}
		return invalid("malformed JSON object")
	}
	if dec.More() {
		return invalid("trailing data after JSON object")
	}
	return nil
}

func (w *wire) envelope(t Topic, receivedAt time.Time) (Envelope, error) {
	switch {
	case w.SchemaVersion == nil || *w.SchemaVersion != SchemaVersion:
		return Envelope{}, invalid("schema_version is not v0")
	case w.Kind == nil || Kind(*w.Kind) != t.Kind:
		return Envelope{}, invalid("kind is missing or does not match topic")
	case w.HubID == nil || *w.HubID != t.HubID:
		return Envelope{}, invalid("hub_id is missing or does not match topic")
	case w.MsgID == nil || !msgIDPattern.MatchString(*w.MsgID):
		return Envelope{}, invalid("msg_id is not a lowercase UUIDv7")
	}
	ts, err := parseUTC(w.TS, "ts")
	if err != nil {
		return Envelope{}, err
	}
	return Envelope{HubID: t.HubID, MsgID: *w.MsgID, TS: ts, ReceivedAt: receivedAt.UTC()}, nil
}

func (w *wire) heartbeat(env Envelope) (*Heartbeat, error) {
	switch {
	case w.AgentVersion == nil || !lengthIn(*w.AgentVersion, 1, 64):
		return nil, invalid("agent_version must be 1 to 64 characters")
	case w.UptimeS == nil || *w.UptimeS < 0:
		return nil, invalid("uptime_s must be a non-negative integer")
	case w.Buffered != nil && *w.Buffered < 0:
		return nil, invalid("buffered must be a non-negative integer")
	}
	return &Heartbeat{Envelope: env, AgentVersion: *w.AgentVersion, UptimeS: *w.UptimeS, Buffered: w.Buffered}, nil
}

func (w *wire) networkCheck(env Envelope) (*NetworkCheck, error) {
	switch {
	case w.Check == nil || (*w.Check != "ping" && *w.Check != "dns"):
		return nil, invalid("check must be ping or dns")
	case w.Target == nil || !lengthIn(*w.Target, 1, 253):
		return nil, invalid("target must be 1 to 253 characters")
	case w.OK == nil:
		return nil, invalid("ok is required")
	case w.Error != nil && !lengthIn(*w.Error, 0, 256):
		return nil, invalid("error must be at most 256 characters")
	}
	latency, err := nullableNonNegative(w.LatencyMS, "latency_ms")
	if err != nil {
		return nil, err
	}
	m := &NetworkCheck{Envelope: env, Check: *w.Check, Target: *w.Target, OK: *w.OK, LatencyMS: latency}
	if w.Error != nil {
		m.Error = *w.Error
	}
	return m, nil
}

func (w *wire) powerReading(env Envelope, t Topic) (*PowerReading, error) {
	switch {
	case w.NodeID == nil || *w.NodeID != t.NodeID:
		return nil, invalid("node_id is missing or does not match topic")
	case w.MainsPresent == nil:
		return nil, invalid("mains_present is required")
	case w.PowerW == nil || !nonNegative(*w.PowerW):
		return nil, invalid("power_w must be a non-negative number")
	case w.CurrentA != nil && !nonNegative(*w.CurrentA):
		return nil, invalid("current_a must be a non-negative number")
	case w.VoltageV != nil && !nonNegative(*w.VoltageV):
		return nil, invalid("voltage_v must be a non-negative number")
	}
	return &PowerReading{
		Envelope: env, NodeID: t.NodeID, MainsPresent: *w.MainsPresent,
		PowerW: *w.PowerW, CurrentA: w.CurrentA, VoltageV: w.VoltageV,
	}, nil
}

func (w *wire) powerOutage(env Envelope, t Topic) (*PowerOutage, error) {
	switch {
	case w.NodeID == nil || *w.NodeID != t.NodeID:
		return nil, invalid("node_id is missing or does not match topic")
	case w.State == nil || (*w.State != OutageStarted && *w.State != OutageEnded):
		return nil, invalid("state must be started or ended")
	}
	started, err := parseUTC(w.StartedAt, "started_at")
	if err != nil {
		return nil, err
	}
	m := &PowerOutage{Envelope: env, NodeID: t.NodeID, State: *w.State, StartedAt: started}
	if w.EndedAt != nil {
		ended, err := parseUTC(w.EndedAt, "ended_at")
		if err != nil {
			return nil, err
		}
		if ended.Before(started) {
			return nil, invalid("ended_at is before started_at")
		}
		m.EndedAt = &ended
	}
	if m.State == OutageEnded && m.EndedAt == nil {
		return nil, invalid("ended_at is required when state is ended")
	}
	return m, nil
}

func parseUTC(s *string, field string) (time.Time, error) {
	if s == nil || !utcPattern.MatchString(*s) {
		return time.Time{}, invalid(field + " is not an RFC 3339 UTC timestamp")
	}
	t, err := time.Parse(time.RFC3339Nano, *s)
	if err != nil {
		return time.Time{}, invalid(field + " is not an RFC 3339 UTC timestamp")
	}
	return t.UTC(), nil
}

func nullableNonNegative(raw json.RawMessage, field string) (*float64, error) {
	if len(raw) == 0 {
		return nil, invalid(field + " is required")
	}
	if string(raw) == "null" {
		return nil, nil
	}
	var v float64
	if err := json.Unmarshal(raw, &v); err != nil || !nonNegative(v) {
		return nil, invalid(fmt.Sprintf("%s must be null or a non-negative number", field))
	}
	return &v, nil
}

func nonNegative(v float64) bool { return v >= 0 && !math.IsInf(v, 0) && !math.IsNaN(v) }

// lengthIn counts characters (code points), as JSON Schema's minLength and
// maxLength do. It also refuses NUL, which Postgres text cannot store: such a
// message is invalid input, not a storage failure to retry.
func lengthIn(s string, lo, hi int) bool {
	if strings.ContainsRune(s, 0) {
		return false
	}
	n := utf8.RuneCountInString(s)
	return n >= lo && n <= hi
}
