package platform

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"
)

const dbRetryInterval = time.Second

// NewPool creates the Postgres pool. Connecting is deferred to fx start, which
// waits for the database until the start timeout; stop closes the pool.
func NewPool(lc fx.Lifecycle, cfg Config, log *slog.Logger) (*pgxpool.Pool, error) {
	pcfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		// pgx redacts the password in parse errors.
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), pcfg)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			if err := waitForDB(ctx, pool, log); err != nil {
				pool.Close()
				return err
			}
			log.Info("postgres connected", "host", pcfg.ConnConfig.Host, "database", pcfg.ConnConfig.Database)
			return nil
		},
		OnStop: func(context.Context) error {
			pool.Close()
			return nil
		},
	})
	return pool, nil
}

func waitForDB(ctx context.Context, p Pinger, log *slog.Logger) error {
	for {
		err := p.Ping(ctx)
		if err == nil {
			return nil
		}
		log.Warn("postgres not ready, retrying", "err", err)
		select {
		case <-ctx.Done():
			return fmt.Errorf("connect to postgres: %w", err)
		case <-time.After(dbRetryInterval):
		}
	}
}
