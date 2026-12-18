// Package adapters holds the homes context's outbound adapters.
package adapters

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/olehmushka/dolen/backend/internal/homes/adapters/db"
	"github.com/olehmushka/dolen/backend/internal/homes/app"
	"github.com/olehmushka/dolen/backend/internal/homes/domain"
)

// foreignKeyViolation is the Postgres SQLSTATE for a missing referenced row.
const foreignKeyViolation = "23503"

// PostgresRepository stores homes and home groups in Postgres (ADR 0001).
type PostgresRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRepository builds the repository on the shared pool.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

// UpdateGroups implements app.Repository. It locks home_groups against other
// writers for the transaction; readers are not blocked.
func (r *PostgresRepository) UpdateGroups(ctx context.Context, fn func(app.GroupTree) error) (err error) {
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
	if err := q.LockGroups(ctx); err != nil {
		return fmt.Errorf("lock home groups: %w", err)
	}
	if err := fn(groupTree{q: q}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// CreateHome implements app.Repository.
func (r *PostgresRepository) CreateHome(ctx context.Context, group domain.GroupID) (domain.HomeID, error) {
	id, err := db.New(r.pool).InsertHome(ctx, optional(group))
	if isForeignKeyViolation(err) {
		return "", domain.ErrGroupNotFound
	}
	if err != nil {
		return "", fmt.Errorf("insert home: %w", err)
	}
	return domain.HomeID(id), nil
}

// ListHomes implements app.Repository. UUIDv7 ids sort by creation time.
func (r *PostgresRepository) ListHomes(ctx context.Context) ([]domain.Home, error) {
	rows, err := db.New(r.pool).ListHomes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list homes: %w", err)
	}
	homes := make([]domain.Home, 0, len(rows))
	for _, row := range rows {
		h := domain.Home{ID: domain.HomeID(row.ID)}
		if row.GroupID != nil {
			h.Group = domain.GroupID(*row.GroupID)
		}
		homes = append(homes, h)
	}
	return homes, nil
}

type groupTree struct {
	q *db.Queries
}

func (t groupTree) Chain(ctx context.Context, id domain.GroupID) ([]domain.GroupID, error) {
	ids, err := t.q.GroupChain(ctx, string(id))
	if err != nil {
		return nil, fmt.Errorf("read group chain: %w", err)
	}
	if len(ids) == 0 {
		return nil, domain.ErrGroupNotFound
	}
	chain := make([]domain.GroupID, 0, len(ids))
	for _, s := range ids {
		chain = append(chain, domain.GroupID(s))
	}
	return chain, nil
}

func (t groupTree) SubtreeHeight(ctx context.Context, id domain.GroupID) (int, error) {
	h, err := t.q.SubtreeHeight(ctx, string(id))
	if err != nil {
		return 0, fmt.Errorf("read subtree height: %w", err)
	}
	if h == 0 {
		return 0, domain.ErrGroupNotFound
	}
	return int(h), nil
}

func (t groupTree) Insert(ctx context.Context, parent domain.GroupID) (domain.GroupID, error) {
	id, err := t.q.InsertGroup(ctx, optional(parent))
	if isForeignKeyViolation(err) {
		return "", domain.ErrGroupNotFound
	}
	if err != nil {
		return "", fmt.Errorf("insert home group: %w", err)
	}
	return domain.GroupID(id), nil
}

func (t groupTree) SetParent(ctx context.Context, id, parent domain.GroupID) error {
	n, err := t.q.SetGroupParent(ctx, db.SetGroupParentParams{ID: string(id), ParentID: optional(parent)})
	if isForeignKeyViolation(err) {
		return domain.ErrGroupNotFound
	}
	if err != nil {
		return fmt.Errorf("update home group: %w", err)
	}
	if n == 0 {
		return domain.ErrGroupNotFound
	}
	return nil
}

func optional(id domain.GroupID) *string {
	if id == "" {
		return nil
	}
	s := string(id)
	return &s
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == foreignKeyViolation
}
