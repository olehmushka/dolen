// Package adapters holds the alerting context's outbound adapters.
package adapters

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/olehmushka/dolen/backend/internal/alerting/adapters/db"
	"github.com/olehmushka/dolen/backend/internal/alerting/domain"
)

// PostgresRepository stores alerts in Postgres (ADR 0001). The partial
// unique index alerts_one_open_idx keeps one open alert per kind, hub and
// node, so Open is idempotent even under concurrent calls.
type PostgresRepository struct {
	q *db.Queries
}

// NewPostgresRepository builds the repository on the shared pool.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{q: db.New(pool)}
}

// Open implements app.Repository.
func (r *PostgresRepository) Open(ctx context.Context, a domain.Alert) (bool, error) {
	n, err := r.q.OpenAlert(ctx, db.OpenAlertParams{
		HomeID: a.HomeID, Kind: string(a.Kind), HubID: a.HubID, NodeID: a.NodeID, Cause: string(a.Cause), OpenedAt: a.OpenedAt,
	})
	if err != nil {
		return false, fmt.Errorf("insert alert: %w", err)
	}
	return n == 1, nil
}

// Resolve implements app.Repository. resolved_at is never set before
// opened_at.
func (r *PostgresRepository) Resolve(ctx context.Context, kind domain.Kind, hubID, nodeID string, at time.Time) (bool, error) {
	n, err := r.q.ResolveAlert(ctx, db.ResolveAlertParams{
		ResolvedAt: at, Kind: string(kind), HubID: hubID, NodeID: nodeID,
	})
	if err != nil {
		return false, fmt.Errorf("resolve alert: %w", err)
	}
	return n > 0, nil
}

// List implements app.Repository.
func (r *PostgresRepository) List(ctx context.Context, state domain.State, limit int) ([]domain.Alert, error) {
	lim := int32(min(max(limit, 0), math.MaxInt32)) // #nosec G115 -- clamped to the int32 range
	var (
		rows []db.Alert
		err  error
	)
	switch state {
	case domain.StateOpen:
		rows, err = r.q.ListOpenAlerts(ctx, lim)
	case domain.StateResolved:
		rows, err = r.q.ListResolvedAlerts(ctx, lim)
	default:
		return nil, fmt.Errorf("list alerts: unknown state %q", state)
	}
	if err != nil {
		return nil, fmt.Errorf("list %s alerts: %w", state, err)
	}
	out := make([]domain.Alert, 0, len(rows))
	for _, row := range rows {
		a := domain.Alert{
			ID: row.ID, HomeID: row.HomeID, Kind: domain.Kind(row.Kind), HubID: row.HubID, NodeID: row.NodeID,
			Cause: domain.Cause(row.Cause), OpenedAt: row.OpenedAt.UTC(),
		}
		if row.ResolvedAt != nil {
			t := row.ResolvedAt.UTC()
			a.ResolvedAt = &t
		}
		out = append(out, a)
	}
	return out, nil
}
