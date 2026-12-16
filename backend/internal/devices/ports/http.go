// Package ports holds the devices context's inbound adapters.
package ports

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/olehmushka/dolen/backend/internal/devices/domain"
)

// HubLister is what the HTTP port needs from the app layer.
type HubLister interface {
	ListHubs(ctx context.Context) ([]*domain.Hub, error)
}

type nodeJSON struct {
	ID        string    `json:"id"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
}

type hubJSON struct {
	ID        string     `json:"id"`
	FirstSeen time.Time  `json:"first_seen"`
	LastSeen  time.Time  `json:"last_seen"`
	Nodes     []nodeJSON `json:"nodes"`
}

type hubsJSON struct {
	Hubs []hubJSON `json:"hubs"`
}

// RegisterHTTP mounts GET /hubs on the shared mux.
func RegisterHTTP(mux *http.ServeMux, svc HubLister, log *slog.Logger) {
	mux.Handle("GET /hubs", HubsHandler(svc, log))
}

// HubsHandler lists every hub with its nodes and last-seen times (UTC).
func HubsHandler(svc HubLister, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		hubs, err := svc.ListHubs(r.Context())
		if err != nil {
			// The error stays in the log, out of the body.
			log.ErrorContext(r.Context(), "list hubs", "err", err)
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":"internal"}`)
			return
		}
		out := hubsJSON{Hubs: make([]hubJSON, 0, len(hubs))}
		for _, h := range hubs {
			hj := hubJSON{ID: string(h.ID()), FirstSeen: h.FirstSeen().UTC(), LastSeen: h.LastSeen().UTC(), Nodes: []nodeJSON{}}
			for _, n := range h.Nodes() {
				hj.Nodes = append(hj.Nodes, nodeJSON{ID: string(n.ID), FirstSeen: n.FirstSeen.UTC(), LastSeen: n.LastSeen.UTC()})
			}
			out.Hubs = append(out.Hubs, hj)
		}
		if err := json.NewEncoder(w).Encode(out); err != nil {
			log.WarnContext(r.Context(), "write hubs response", "err", err)
		}
	})
}
