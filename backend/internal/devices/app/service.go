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
	// UpdateHub loads hub id, runs fn on it and saves the result, all in one
	// transaction. Concurrent calls for the same hub are serialised. It
	// returns domain.ErrHubNotFound when the hub does not exist: a hub never
	// registers itself (ADR 0007).
	UpdateHub(ctx context.Context, id domain.HubID, fn func(*domain.Hub) error) error
	// InsertHub stores a new hub. It returns false, and changes nothing, when
	// the hub exists. It returns domain.ErrHomeNotFound for an unknown home.
	InsertHub(ctx context.Context, h *domain.Hub) (bool, error)
	// GetHub returns domain.ErrHubNotFound when the hub is unknown.
	GetHub(ctx context.Context, id domain.HubID) (*domain.Hub, error)
	// ListHubs returns every hub with its nodes, ordered by id.
	ListHubs(ctx context.Context) ([]*domain.Hub, error)
}

// Service runs the devices commands and queries.
//
// Only a hub that exists, with a home, is updated. Since #51 a hub no longer
// registers on first contact; pairing (row F) will create hubs.
type Service struct {
	repo HubRepository
}

// NewService builds the service.
func NewService(repo HubRepository) *Service {
	return &Service{repo: repo}
}

// RecordHeartbeat moves the last-seen of hub hubID to at. It returns
// domain.ErrHubNotFound for an unknown hub. Callers pass the time the backend received the message,
// not the agent's own timestamp: agent clocks can drift and buffered
// messages arrive late.
func (s *Service) RecordHeartbeat(ctx context.Context, hubID string, at time.Time) error {
	id, err := domain.ParseHubID(hubID)
	if err != nil {
		return fmt.Errorf("record heartbeat: %w", err)
	}
	if err := s.repo.UpdateHub(ctx, id, func(h *domain.Hub) error {
		h.Seen(at)
		return nil
	}); err != nil {
		return fmt.Errorf("record heartbeat for hub %s: %w", id, err)
	}
	return nil
}

// RecordNodeSeen registers node nodeID behind hub hubID on first contact
// and moves both last-seen times to at. The node joins the hub's home. It
// returns domain.ErrHubNotFound for an unknown hub.
func (s *Service) RecordNodeSeen(ctx context.Context, hubID, nodeID string, at time.Time) error {
	hid, err := domain.ParseHubID(hubID)
	if err != nil {
		return fmt.Errorf("record node seen: %w", err)
	}
	nid, err := domain.ParseNodeID(nodeID)
	if err != nil {
		return fmt.Errorf("record node seen: %w", err)
	}
	if err := s.repo.UpdateHub(ctx, hid, func(h *domain.Hub) error {
		h.NodeSeen(nid, at)
		return nil
	}); err != nil {
		return fmt.Errorf("record node %s seen for hub %s: %w", nid, hid, err)
	}
	return nil
}

// AddHub adds hub hubID to home homeID without pairing, for dev and tests
// (dolenctl add-hub). Pairing (row F, claim) replaces it. It returns true
// when it added the hub and false when the hub was already in that home. It
// returns domain.ErrHubInOtherHome when the hub belongs to another home and
// domain.ErrHomeNotFound for an unknown home.
func (s *Service) AddHub(ctx context.Context, hubID, homeID string, at time.Time) (bool, error) {
	id, err := domain.ParseNewHubID(hubID)
	if err != nil {
		return false, fmt.Errorf("add hub: %w", err)
	}
	home, err := domain.ParseHomeID(homeID)
	if err != nil {
		return false, fmt.Errorf("add hub: %w", err)
	}
	added, err := s.repo.InsertHub(ctx, domain.NewHub(id, home, at))
	if err != nil {
		return false, fmt.Errorf("add hub %s: %w", id, err)
	}
	if added {
		return true, nil
	}
	h, err := s.repo.GetHub(ctx, id)
	if err != nil {
		return false, fmt.Errorf("add hub %s: %w", id, err)
	}
	if h.HomeID() != home {
		return false, fmt.Errorf("add hub %s: %w", id, domain.ErrHubInOtherHome)
	}
	return false, nil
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

// HomeOf returns the home_id of hub hubID, or domain.ErrHubNotFound.
// Telemetry uses it through an interface of its own, before it stores a
// message.
func (s *Service) HomeOf(ctx context.Context, hubID string) (string, error) {
	id, err := domain.ParseHubID(hubID)
	if err != nil {
		return "", fmt.Errorf("home of hub: %w", err)
	}
	h, err := s.repo.GetHub(ctx, id)
	if err != nil {
		return "", fmt.Errorf("home of hub %s: %w", id, err)
	}
	return h.HomeID(), nil
}

// ListHubs returns every registered hub with its nodes, ordered by id.
func (s *Service) ListHubs(ctx context.Context) ([]*domain.Hub, error) {
	hubs, err := s.repo.ListHubs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list hubs: %w", err)
	}
	return hubs, nil
}
