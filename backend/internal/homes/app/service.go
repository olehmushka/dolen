// Package app holds the homes use cases and the interfaces they need.
package app

import (
	"context"
	"fmt"

	"github.com/olehmushka/dolen/backend/internal/homes/domain"
)

// GroupTree reads and changes home groups inside one transaction that
// UpdateGroups opens. Missing groups give domain.ErrGroupNotFound.
type GroupTree interface {
	// Chain returns id, then its ancestors up to the root.
	Chain(ctx context.Context, id domain.GroupID) ([]domain.GroupID, error)
	// SubtreeHeight returns the levels of id and its descendants: 1 for a
	// group with no children.
	SubtreeHeight(ctx context.Context, id domain.GroupID) (int, error)
	// Insert stores a new group under parent (empty: a root group).
	Insert(ctx context.Context, parent domain.GroupID) (domain.GroupID, error)
	// SetParent moves id under parent (empty: makes it a root group).
	SetParent(ctx context.Context, id, parent domain.GroupID) error
}

// Repository stores homes and home groups.
type Repository interface {
	// UpdateGroups runs fn in one transaction. No other UpdateGroups call
	// changes the group tree until it ends, so a check and its write see
	// the same tree.
	UpdateGroups(ctx context.Context, fn func(GroupTree) error) error
	// CreateHome stores a new home in group (empty: no group). It returns
	// domain.ErrGroupNotFound when group does not exist.
	CreateHome(ctx context.Context, group domain.GroupID) (domain.HomeID, error)
	// ListHomes returns every home, oldest first.
	ListHomes(ctx context.Context) ([]domain.Home, error)
}

// Service runs the homes admin commands.
type Service struct {
	repo Repository
}

// NewService builds the service.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// CreateHome creates a home in group (empty: no group) and returns its id.
func (s *Service) CreateHome(ctx context.Context, group domain.GroupID) (domain.HomeID, error) {
	id, err := s.repo.CreateHome(ctx, group)
	if err != nil {
		return "", fmt.Errorf("create home: %w", err)
	}
	return id, nil
}

// CreateGroup creates a home group under parent (empty: a root group) and
// returns its id. It refuses nesting deeper than domain.MaxDepth.
func (s *Service) CreateGroup(ctx context.Context, parent domain.GroupID) (domain.GroupID, error) {
	var id domain.GroupID
	err := s.repo.UpdateGroups(ctx, func(t GroupTree) error {
		chain, err := chainOf(ctx, t, parent)
		if err != nil {
			return err
		}
		if err := domain.ValidateParent("", chain, 1); err != nil {
			return err
		}
		id, err = t.Insert(ctx, parent)
		return err
	})
	if err != nil {
		return "", fmt.Errorf("create home group: %w", err)
	}
	return id, nil
}

// SetGroupParent moves group under parent (empty: makes it a root group).
// It refuses a cycle and nesting deeper than domain.MaxDepth.
func (s *Service) SetGroupParent(ctx context.Context, group, parent domain.GroupID) error {
	err := s.repo.UpdateGroups(ctx, func(t GroupTree) error {
		height, err := t.SubtreeHeight(ctx, group)
		if err != nil {
			return err
		}
		chain, err := chainOf(ctx, t, parent)
		if err != nil {
			return err
		}
		if err := domain.ValidateParent(group, chain, height); err != nil {
			return err
		}
		return t.SetParent(ctx, group, parent)
	})
	if err != nil {
		return fmt.Errorf("set parent of home group %s: %w", group, err)
	}
	return nil
}

// ListHomes returns every home, oldest first.
func (s *Service) ListHomes(ctx context.Context) ([]domain.Home, error) {
	homes, err := s.repo.ListHomes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list homes: %w", err)
	}
	return homes, nil
}

func chainOf(ctx context.Context, t GroupTree, parent domain.GroupID) ([]domain.GroupID, error) {
	if parent == "" {
		return nil, nil
	}
	return t.Chain(ctx, parent)
}
