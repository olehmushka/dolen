package platform

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const healthPingTimeout = 2 * time.Second

// Pinger is the part of the database the health check needs.
type Pinger interface {
	Ping(ctx context.Context) error
}

// RegisterHealth mounts GET /healthz: 200 when Postgres answers, 503 otherwise.
func RegisterHealth(mux *http.ServeMux, pool *pgxpool.Pool) {
	mux.Handle("GET /healthz", HealthHandler(pool))
}

// HealthHandler reports whether the database answers a ping.
func HealthHandler(db Pinger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), healthPingTimeout)
		defer cancel()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if err := db.Ping(ctx); err != nil {
			// The error stays out of the body: it can name hosts and users.
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"status":"unavailable"}`)
			return
		}
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	})
}

// Probe calls this process's own /healthz on loopback and returns an exit
// code (0 healthy, 1 not). It is the container healthcheck: the distroless
// image has no shell or curl.
func Probe() int {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	_, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return 1
	}
	port, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil {
		return 1
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/healthz", port)
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url) // #nosec G704 -- fixed loopback host, numeric port, own endpoint
	if err != nil {
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
