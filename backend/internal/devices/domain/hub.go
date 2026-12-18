// Package domain holds the device registry model: hubs, their power nodes and
// when each was last heard from. It imports nothing from outer layers.
package domain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

var (
	// ErrInvalidID means an id does not match the contract's deviceId pattern.
	ErrInvalidID = errors.New("invalid device id")
	// ErrHubNotFound means no hub with that id has been registered.
	ErrHubNotFound = errors.New("hub not found")
)

// idPattern is deviceId from api/v0/schemas/envelope.schema.json.
var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// HubID is an opaque generated hub id. It is never a name, address or MAC.
type HubID string

// NodeID is an opaque generated power-node id, unique within its hub.
type NodeID string

// ParseHubID validates s against the contract pattern.
func ParseHubID(s string) (HubID, error) {
	if !idPattern.MatchString(s) {
		return "", fmt.Errorf("hub id: %w", ErrInvalidID)
	}
	return HubID(s), nil
}

// ParseNodeID validates s against the contract pattern.
func ParseNodeID(s string) (NodeID, error) {
	if !idPattern.MatchString(s) {
		return "", fmt.Errorf("node id: %w", ErrInvalidID)
	}
	return NodeID(s), nil
}

// Node is a power node behind a hub.
type Node struct {
	ID        NodeID
	FirstSeen time.Time
	LastSeen  time.Time
}

// Hub is a home agent and the nodes it relays for. It belongs to one home
// (ADR 0006); its nodes belong to the same home.
type Hub struct {
	id        HubID
	homeID    string
	firstSeen time.Time
	lastSeen  time.Time
	nodes     []Node
}

// NewHub makes a hub of home homeID, first heard from at at. A hub never
// registers itself: pairing (row F) binds it to a home.
func NewHub(id HubID, homeID string, at time.Time) *Hub {
	at = at.UTC()
	return &Hub{id: id, homeID: homeID, firstSeen: at, lastSeen: at}
}

// RestoreHub rebuilds a stored hub. Only adapters call it.
func RestoreHub(id HubID, homeID string, firstSeen, lastSeen time.Time, nodes []Node) *Hub {
	h := &Hub{id: id, homeID: homeID, firstSeen: firstSeen.UTC(), lastSeen: lastSeen.UTC(), nodes: slices.Clone(nodes)}
	h.sortNodes()
	return h
}

func (h *Hub) ID() HubID            { return h.id }
func (h *Hub) HomeID() string       { return h.homeID }
func (h *Hub) FirstSeen() time.Time { return h.firstSeen }
func (h *Hub) LastSeen() time.Time  { return h.lastSeen }

// Nodes returns a copy of the hub's nodes, sorted by id.
func (h *Hub) Nodes() []Node { return slices.Clone(h.nodes) }

// Seen records that the hub was heard from at at. Last-seen only moves
// forward, so a late or replayed message never makes a hub look older.
func (h *Hub) Seen(at time.Time) {
	at = at.UTC()
	if at.After(h.lastSeen) {
		h.lastSeen = at
	}
}

// NodeSeen records that node id was heard from at at, registering it on first
// sight. A node message travels through its hub, so the hub is seen too.
func (h *Hub) NodeSeen(id NodeID, at time.Time) {
	at = at.UTC()
	h.Seen(at)
	for i := range h.nodes {
		if h.nodes[i].ID == id {
			if at.After(h.nodes[i].LastSeen) {
				h.nodes[i].LastSeen = at
			}
			return
		}
	}
	h.nodes = append(h.nodes, Node{ID: id, FirstSeen: at, LastSeen: at})
	h.sortNodes()
}

func (h *Hub) sortNodes() {
	slices.SortFunc(h.nodes, func(a, b Node) int { return strings.Compare(string(a.ID), string(b.ID)) })
}
