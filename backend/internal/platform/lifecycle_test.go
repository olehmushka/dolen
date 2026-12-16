package platform

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
)

// TestServerLifecycle starts the HTTP server through fx, serves /healthz,
// then stops it and checks the port is released (graceful shutdown).
func TestServerLifecycle(t *testing.T) {
	addr := freeAddr(t)
	cfg := Config{HTTPAddr: addr, LogFormat: "text", ShutdownTimeout: 2 * time.Second}

	app := fxtest.New(t,
		fx.NopLogger,
		fx.Supply(cfg),
		fx.Provide(
			func() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) },
			NewMux,
			NewServer,
		),
		fx.Invoke(
			func(mux *http.ServeMux) { mux.Handle("GET /healthz", HealthHandler(stubPinger{})) },
			func(*http.Server) {},
		),
	)
	app.RequireStart()

	resp, err := http.Get("http://" + addr + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	app.RequireStop()

	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(context.Background(), "tcp", addr)
	if err == nil {
		_ = conn.Close()
		t.Fatal("server still accepts connections after stop")
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}
