package platform

import (
	"net/http"

	"go.uber.org/fx"
)

// Module provides Config, *slog.Logger, *pgxpool.Pool and *http.ServeMux to
// the bounded contexts. Start order: Postgres ping, migrations, HTTP listen.
// Stop runs in reverse: HTTP drain, then pool close.
var Module = fx.Module("platform",
	fx.Provide(
		LoadConfig,
		NewLogger,
		NewPool,
		NewMux,
		NewServer,
	),
	fx.Invoke(
		RunMigrations,
		RegisterHealth,
		func(*http.Server) {}, // force the server and its lifecycle hooks
	),
)
