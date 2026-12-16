// Package app holds the devices use cases and the interfaces they need.
package app

import (
	"context"
	"fmt"
	"time"

	"github.com/olehmushka/dolen/backend/internal/devices/domain"
)

// HubRepository stores hubs and their nodes.
type HubRepository interface {
	// UpdateHub loads hub id, registering it with domain.NewHub(id, at) when
	// it does not exist yet, runs fn on it and saves the result, all in one
	// transaction. Concurrent calls for the same hub are serialised.
	UpdateHub(ctx context.Context, id domain.HubID, at time.Time, fn func(*domain.Hub) error) error
	// GetHub returns domain.ErrHubNotFound when the hub is unknown.
	GetHub(ctx context.Context, id domain.HubID) (*domain.Hub, error)
	// ListHubs returns every hub with its nodes, ordered by id.
	ListHubs(ctx context.Context) ([]*domain.Hub, error)
}

// Service runs the devices commands and queries.
//
// In M1 any hub that reaches the backend is registered on first contact; the
// only gate is the MQTT broker's dev password. Pairing replaces this later.
type Service struct {
	repo HubRepository
}

// NewService builds the service.
func NewService(repo HubRepository) *Service {
	return &Service{repo: repo}
}

// RecordHeartbeat registers hub hubID on first contact and moves its
// last-seen to at. Callers pass the time the backend received the message,
// not the agent's own timestamp: agent clocks can drift and buffered
// messages arrive late.
func (s *Service) RecordHeartbeat(ctx context.Context, hubID string, at time.Time) error {
	id, err := domain.ParseHubID(hubID)
	if err != nil {
		return fmt.Errorf("record heartbeat: %w", err)
	}
	if err := s.repo.UpdateHub(ctx, id, at, func(h *domain.Hub) error {
		h.Seen(at)
		return nil
	}); err != nil {
		return fmt.Errorf("record heartbeat for hub %s: %w", id, err)
	}
	return nil
}

// RecordNodeSeen registers node nodeID behind hub hubID on first contact
// (and the hub too, if new) and moves both last-seen times to at.
func (s *Service) RecordNodeSeen(ctx context.Context, hubID, nodeID string, at time.Time) error {
	hid, err := domain.ParseHubID(hubID)
	if err != nil {
		return fmt.Errorf("record node seen: %w", err)
	}
	nid, err := domain.ParseNodeID(nodeID)
	if err != nil {
		return fmt.Errorf("record node seen: %w", err)
	}
	if err := s.repo.UpdateHub(ctx, hid, at, func(h *domain.Hub) error {
		h.NodeSeen(nid, at)
		return nil
	}); err != nil {
		return fmt.Errorf("record node %s seen for hub %s: %w", nid, hid, err)
	}
	return nil
}

// LastSeen returns when hub hubID was last heard from, or
// domain.ErrHubNotFound. Alerting uses it through an interface of its own.
func (s *Service) LastSeen(ctx context.Context, hubID string) (time.Time, error) {
	id, err := domain.ParseHubID(hubID)
	if err != nil {
		return time.Time{}, fmt.Errorf("last seen: %w", err)
	}
	h, err := s.repo.GetHub(ctx, id)
	if err != nil {
		return time.Time{}, fmt.Errorf("last seen for hub %s: %w", id, err)
	}
	return h.LastSeen(), nil
}

// ListHubs returns every registered hub with its nodes, ordered by id.
func (s *Service) ListHubs(ctx context.Context) ([]*domain.Hub, error) {
	hubs, err := s.repo.ListHubs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list hubs: %w", err)
	}
	return hubs, nil
}
