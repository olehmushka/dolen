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

	"github.com/olehmushka/dolen/backend/internal/alerting/domain"
)

type fakeLister struct {
	alerts   []domain.Alert
	err      error
	gotState domain.State
	gotLimit int
}

func (f *fakeLister) ListAlerts(_ context.Context, state domain.State, limit int) ([]domain.Alert, error) {
	f.gotState, f.gotLimit = state, limit
	return f.alerts, f.err
}

func get(t *testing.T, svc *fakeLister, url string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	RegisterHTTP(mux, svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, url, nil))
	return rec
}

func TestAlertsOpen(t *testing.T) {
	opened := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	svc := &fakeLister{alerts: []domain.Alert{
		{ID: "019b2a40-0000-7000-8000-000000000001", Kind: domain.KindInternetDown, HubID: "hub-1", Cause: domain.CauseChecksFailing, OpenedAt: opened},
		{ID: "019b2a40-0000-7000-8000-000000000002", Kind: domain.KindPowerOutage, HubID: "hub-1", NodeID: "node-01", OpenedAt: opened},
	}}
	for _, url := range []string{"/alerts", "/alerts?state=open"} {
		rec := get(t, svc, url)
		if rec.Code != http.StatusOK || svc.gotState != domain.StateOpen {
			t.Fatalf("%s: code %d state %q", url, rec.Code, svc.gotState)
		}
		want := `{"alerts":[` +
			`{"id":"019b2a40-0000-7000-8000-000000000001","kind":"internet_down","state":"open","hub_id":"hub-1","cause":"checks_failing","opened_at":"2026-12-16T10:00:00Z","resolved_at":null},` +
			`{"id":"019b2a40-0000-7000-8000-000000000002","kind":"power_outage","state":"open","hub_id":"hub-1","node_id":"node-01","opened_at":"2026-12-16T10:00:00Z","resolved_at":null}]}`
		if got := strings.TrimSpace(rec.Body.String()); got != want {
			t.Fatalf("%s body:\n got %s\nwant %s", url, got, want)
		}
		if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("headers %v", rec.Header())
		}
	}
}

func TestAlertsResolvedEmpty(t *testing.T) {
	svc := &fakeLister{}
	rec := get(t, svc, "/alerts?state=resolved")
	if rec.Code != http.StatusOK || svc.gotState != domain.StateResolved || svc.gotLimit != 100 {
		t.Fatalf("code %d state %q limit %d", rec.Code, svc.gotState, svc.gotLimit)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"alerts":[]}` {
		t.Fatalf("body %s", got)
	}
}

func TestAlertsBadState(t *testing.T) {
	rec := get(t, &fakeLister{}, "/alerts?state=%3Cscript%3E")
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "script") {
		t.Fatalf("code %d body %s", rec.Code, rec.Body)
	}
}

func TestAlertsInternalError(t *testing.T) {
	rec := get(t, &fakeLister{err: errors.New("pq: secret detail")}, "/alerts")
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("code %d body %s", rec.Code, rec.Body)
	}
}

func TestAlertsMethodNotAllowed(t *testing.T) {
	mux := http.NewServeMux()
	RegisterHTTP(mux, &fakeLister{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/alerts", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("code %d", rec.Code)
	}
}
