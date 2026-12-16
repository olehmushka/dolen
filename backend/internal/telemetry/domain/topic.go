// Package domain holds the telemetry model: the v0 messages from api/v0, their
// validation, and the events raised when one is stored. Every message comes
// from MQTT and is untrusted until Parse accepts it. The package imports
// nothing from outer layers.
package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ErrInvalidMessage means a topic or payload broke the v0 contract. The
// wrapped text names the rule that failed; it never echoes input values.
var ErrInvalidMessage = errors.New("invalid telemetry message")

// Kind is a v0 message type (the envelope's kind field).
type Kind string

const (
	KindHeartbeat    Kind = "heartbeat"
	KindNetworkCheck Kind = "network_check"
	KindPowerReading Kind = "power_reading"
	KindPowerOutage  Kind = "power_outage"
)

// SchemaVersion is the only version this backend accepts.
const SchemaVersion = "v0"

// SubscribeFilter is the MQTT filter that covers every v0 topic.
const SubscribeFilter = "dolen/" + SchemaVersion + "/+/#"

// idPattern is deviceId from api/v0/schemas/envelope.schema.json.
var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// Topic is a parsed v0 topic. NodeID is empty for hub topics.
type Topic struct {
	Kind   Kind
	HubID  string
	NodeID string
}

// ParseTopic accepts exactly the four v0 topic shapes from api/README.md:
//
//	dolen/v0/<hub_id>/heartbeat
//	dolen/v0/<hub_id>/network/check
//	dolen/v0/<hub_id>/power/<node_id>/reading
//	dolen/v0/<hub_id>/power/<node_id>/outage
func ParseTopic(s string) (Topic, error) {
	// More than 6 parts is never valid; cap the split so a long topic made
	// of slashes costs nothing.
	parts := strings.SplitN(s, "/", 7)
	if len(parts) < 4 || parts[0] != "dolen" || parts[1] != SchemaVersion {
		return Topic{}, invalid("topic is not dolen/v0/...")
	}
	hub := parts[2]
	if !idPattern.MatchString(hub) {
		return Topic{}, invalid("topic hub id is not a device id")
	}
	rest := parts[3:]
	switch {
	case len(rest) == 1 && rest[0] == "heartbeat":
		return Topic{Kind: KindHeartbeat, HubID: hub}, nil
	case len(rest) == 2 && rest[0] == "network" && rest[1] == "check":
		return Topic{Kind: KindNetworkCheck, HubID: hub}, nil
	case len(rest) == 3 && rest[0] == "power":
		node := rest[1]
		if !idPattern.MatchString(node) {
			return Topic{}, invalid("topic node id is not a device id")
		}
		switch rest[2] {
		case "reading":
			return Topic{Kind: KindPowerReading, HubID: hub, NodeID: node}, nil
		case "outage":
			return Topic{Kind: KindPowerOutage, HubID: hub, NodeID: node}, nil
		}
	}
	return Topic{}, invalid("unknown v0 topic")
}

func invalid(reason string) error {
	return fmt.Errorf("%w: %s", ErrInvalidMessage, reason)
}
