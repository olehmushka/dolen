// Package adapters holds the telemetry context's outbound adapters.
package adapters

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/olehmushka/dolen/backend/internal/telemetry/adapters/db"
	"github.com/olehmushka/dolen/backend/internal/telemetry/domain"
)

// PostgresRepository stores telemetry messages in Postgres (ADR 0001), one
// table per kind, keyed by msg_id.
type PostgresRepository struct {
	q *db.Queries
}

// NewPostgresRepository builds the repository on the shared pool.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{q: db.New(pool)}
}

// Save implements app.Repository. Each insert is one statement with
// ON CONFLICT (msg_id) DO NOTHING, so concurrent duplicates are safe too.
func (r *PostgresRepository) Save(ctx context.Context, m domain.Message) (bool, error) {
	if m.Meta().HomeID == "" {
		return false, fmt.Errorf("save %s: no home assigned", m.Kind())
	}
	var (
		n   int64
		err error
	)
	switch m := m.(type) {
	case *domain.Heartbeat:
		n, err = r.q.InsertHeartbeat(ctx, db.InsertHeartbeatParams{
			MsgID: m.MsgID, HubID: m.HubID, HomeID: m.HomeID, Ts: m.TS, ReceivedAt: m.ReceivedAt,
			AgentVersion: m.AgentVersion, UptimeS: m.UptimeS, Buffered: m.Buffered,
		})
	case *domain.NetworkCheck:
		var errText *string
		if m.Error != "" {
			errText = &m.Error
		}
		n, err = r.q.InsertNetworkCheck(ctx, db.InsertNetworkCheckParams{
			MsgID: m.MsgID, HubID: m.HubID, HomeID: m.HomeID, Ts: m.TS, ReceivedAt: m.ReceivedAt,
			CheckKind: m.Check, Target: m.Target, Ok: m.OK, LatencyMs: m.LatencyMS, Error: errText,
		})
	case *domain.PowerReading:
		n, err = r.q.InsertPowerReading(ctx, db.InsertPowerReadingParams{
			MsgID: m.MsgID, HubID: m.HubID, HomeID: m.HomeID, NodeID: m.NodeID, Ts: m.TS, ReceivedAt: m.ReceivedAt,
			MainsPresent: m.MainsPresent, PowerW: m.PowerW, CurrentA: m.CurrentA, VoltageV: m.VoltageV,
		})
	case *domain.PowerOutage:
		n, err = r.q.InsertPowerOutage(ctx, db.InsertPowerOutageParams{
			MsgID: m.MsgID, HubID: m.HubID, HomeID: m.HomeID, NodeID: m.NodeID, Ts: m.TS, ReceivedAt: m.ReceivedAt,
			State: m.State, StartedAt: m.StartedAt, EndedAt: m.EndedAt,
		})
	default:
		return false, fmt.Errorf("save: unsupported message type %T", m)
	}
	if err != nil {
		return false, fmt.Errorf("insert %s: %w", m.Kind(), err)
	}
	return n == 1, nil
}
