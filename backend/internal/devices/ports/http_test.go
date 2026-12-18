package ports

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/olehmushka/dolen/backend/internal/devices/domain"
)

type stubLister struct {
	hubs []*domain.Hub
	err  error
}

func (s stubLister) ListHubs(context.Context) ([]*domain.Hub, error) { return s.hubs, s.err }

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func get(t *testing.T, svc HubLister) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	RegisterHTTP(mux, svc, discard)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/hubs", nil))
	return rec
}

func TestHubsHandler(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	h := domain.NewHub("hub-1", "019b2a40-1c2d-7e3f-8a4b-5c6d7e8f9a0b", t0)
	h.NodeSeen("node-1", t0.Add(time.Minute))
	tests := []struct {
		name     string
		svc      stubLister
		wantCode int
		wantBody string
	}{
		{"empty", stubLister{}, http.StatusOK, `{"hubs":[]}`},
		{
			"hub with node", stubLister{hubs: []*domain.Hub{h, domain.NewHub("hub-2", "019b2a40-1c2d-7e3f-8a4b-5c6d7e8f9a0b", t0)}}, http.StatusOK,
			`{"hubs":[` +
				`{"id":"hub-1","first_seen":"2026-12-16T10:00:00Z","last_seen":"2026-12-16T10:01:00Z",` +
				`"nodes":[{"id":"node-1","first_seen":"2026-12-16T10:01:00Z","last_seen":"2026-12-16T10:01:00Z"}]},` +
				`{"id":"hub-2","first_seen":"2026-12-16T10:00:00Z","last_seen":"2026-12-16T10:00:00Z","nodes":[]}]}`,
		},
		{"error", stubLister{err: errors.New("dial tcp postgres:5432: refused")}, http.StatusInternalServerError, `{"error":"internal"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := get(t, tt.svc)
			if rec.Code != tt.wantCode {
				t.Fatalf("code = %d, want %d", rec.Code, tt.wantCode)
			}
			if body := strings.TrimSpace(rec.Body.String()); body != tt.wantBody {
				t.Fatalf("body = %s\nwant %s", body, tt.wantBody)
			}
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing Cache-Control: no-store")
			}
		})
	}
}

func TestHubsHandlerMethod(t *testing.T) {
	mux := http.NewServeMux()
	RegisterHTTP(mux, stubLister{}, discard)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/hubs", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /hubs = %d, want 405", rec.Code)
	}
}
