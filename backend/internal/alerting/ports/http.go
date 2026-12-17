// Package ports holds the alerting context's inbound adapters.
package ports

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/olehmushka/dolen/backend/internal/alerting/app"
	"github.com/olehmushka/dolen/backend/internal/alerting/domain"
)

// AlertLister is what the HTTP port needs from the app layer.
type AlertLister interface {
	ListAlerts(ctx context.Context, state domain.State, limit int) ([]domain.Alert, error)
}

type alertJSON struct {
	ID         string     `json:"id"` // UUIDv7
	Kind       string     `json:"kind"`
	State      string     `json:"state"`
	HubID      string     `json:"hub_id"`
	NodeID     string     `json:"node_id,omitempty"`
	Cause      string     `json:"cause,omitempty"`
	OpenedAt   time.Time  `json:"opened_at"`
	ResolvedAt *time.Time `json:"resolved_at"`
}

type alertsJSON struct {
	Alerts []alertJSON `json:"alerts"`
}

// RegisterHTTP mounts GET /alerts on the shared mux.
func RegisterHTTP(mux *http.ServeMux, svc AlertLister, log *slog.Logger) {
	mux.Handle("GET /alerts", AlertsHandler(svc, log))
}

// AlertsHandler lists alerts: ?state=open (the default, oldest first, at
// most app.MaxOpenListed) or ?state=resolved (newest first, at most
// app.MaxResolvedListed). Any other state is a 400.
func AlertsHandler(svc AlertLister, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")

		var (
			state domain.State
			limit int
		)
		switch r.URL.Query().Get("state") {
		case "", string(domain.StateOpen):
			state, limit = domain.StateOpen, app.MaxOpenListed
		case string(domain.StateResolved):
			state, limit = domain.StateResolved, app.MaxResolvedListed
		default:
			// The value is not echoed back.
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"state must be open or resolved"}`)
			return
		}

		alerts, err := svc.ListAlerts(r.Context(), state, limit)
		if err != nil {
			// The error stays in the log, out of the body.
			log.ErrorContext(r.Context(), "list alerts", "state", string(state), "err", err)
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":"internal"}`)
			return
		}
		out := alertsJSON{Alerts: make([]alertJSON, 0, len(alerts))}
		for _, a := range alerts {
			out.Alerts = append(out.Alerts, alertJSON{
				ID: a.ID, Kind: string(a.Kind), State: string(a.State()), HubID: a.HubID, NodeID: a.NodeID,
				Cause: string(a.Cause), OpenedAt: a.OpenedAt.UTC(), ResolvedAt: a.ResolvedAt,
			})
		}
		if err := json.NewEncoder(w).Encode(out); err != nil {
			log.WarnContext(r.Context(), "write alerts response", "err", err)
		}
	})
}
