// Package adapters holds the devices context's outbound adapters.
package adapters

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/olehmushka/dolen/backend/internal/devices/adapters/db"
	"github.com/olehmushka/dolen/backend/internal/devices/domain"
)

// foreignKeyViolation is the Postgres SQLSTATE for a missing referenced row.
const foreignKeyViolation = "23503"

// PostgresHubRepository stores hubs and nodes in Postgres (ADR 0001).
type PostgresHubRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresHubRepository builds the repository on the shared pool.
func NewPostgresHubRepository(pool *pgxpool.Pool) *PostgresHubRepository {
	return &PostgresHubRepository{pool: pool}
}

// UpdateHub implements app.HubRepository. The hub row is locked, so
// concurrent updates of one hub run one after another.
func (r *PostgresHubRepository) UpdateHub(ctx context.Context, id domain.HubID, fn func(*domain.Hub) error) (err error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()
	q := db.New(tx)

	row, err := q.LockHub(ctx, string(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrHubNotFound
	}
	if err != nil {
		return fmt.Errorf("lock hub: %w", err)
	}
	h, err := loadHub(ctx, q, row)
	if err != nil {
		return err
	}
	if err := fn(h); err != nil {
		return err
	}
	if err := q.UpdateHubLastSeen(ctx, db.UpdateHubLastSeenParams{ID: string(id), LastSeenAt: h.LastSeen()}); err != nil {
		return fmt.Errorf("update hub: %w", err)
	}
	for _, n := range h.Nodes() {
		if err := q.UpsertNode(ctx, db.UpsertNodeParams{
			HubID: string(id), ID: string(n.ID), HomeID: h.HomeID(), FirstSeenAt: n.FirstSeen, LastSeenAt: n.LastSeen,
		}); err != nil {
			return fmt.Errorf("upsert node: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// InsertHub implements app.HubRepository.
func (r *PostgresHubRepository) InsertHub(ctx context.Context, h *domain.Hub) (bool, error) {
	n, err := db.New(r.pool).InsertHub(ctx, db.InsertHubParams{
		ID: string(h.ID()), HomeID: h.HomeID(), FirstSeenAt: h.FirstSeen(), LastSeenAt: h.LastSeen(),
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == foreignKeyViolation {
		return false, domain.ErrHomeNotFound
	}
	if err != nil {
		return false, fmt.Errorf("insert hub: %w", err)
	}
	return n == 1, nil
}

// GetHub implements app.HubRepository.
func (r *PostgresHubRepository) GetHub(ctx context.Context, id domain.HubID) (*domain.Hub, error) {
	q := db.New(r.pool)
	row, err := q.GetHub(ctx, string(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrHubNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get hub: %w", err)
	}
	return loadHub(ctx, q, row)
}

// ListHubs implements app.HubRepository.
func (r *PostgresHubRepository) ListHubs(ctx context.Context) ([]*domain.Hub, error) {
	q := db.New(r.pool)
	rows, err := q.ListHubs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list hubs: %w", err)
	}
	nodeRows, err := q.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	byHub := make(map[string][]domain.Node, len(rows))
	for _, n := range nodeRows {
		byHub[n.HubID] = append(byHub[n.HubID], toNode(n))
	}
	hubs := make([]*domain.Hub, 0, len(rows))
	for _, row := range rows {
		hubs = append(hubs, domain.RestoreHub(domain.HubID(row.ID), row.HomeID, row.FirstSeenAt, row.LastSeenAt, byHub[row.ID]))
	}
	return hubs, nil
}

func loadHub(ctx context.Context, q *db.Queries, row db.Hub) (*domain.Hub, error) {
	nodeRows, err := q.ListNodesByHub(ctx, row.ID)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}
	nodes := make([]domain.Node, 0, len(nodeRows))
	for _, n := range nodeRows {
		nodes = append(nodes, toNode(n))
	}
	return domain.RestoreHub(domain.HubID(row.ID), row.HomeID, row.FirstSeenAt, row.LastSeenAt, nodes), nil
}

func toNode(n db.Node) domain.Node {
	return domain.Node{ID: domain.NodeID(n.ID), FirstSeen: n.FirstSeenAt.UTC(), LastSeen: n.LastSeenAt.UTC()}
}
