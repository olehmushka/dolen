package platform

import (
	"net/http"

	"go.uber.org/fx"
)

// CoreModule provides Config and *pgxpool.Pool: what both the server and
// the admin CLI need. It does not run migrations.
var CoreModule = fx.Options(
	fx.Provide(
		LoadConfig,
		NewPool,
	),
)

// Module provides Config, *slog.Logger, *pgxpool.Pool and *http.ServeMux to
// the bounded contexts. Start order: Postgres ping, migrations, HTTP listen.
// Stop runs in reverse: HTTP drain, then pool close.
var Module = fx.Module("platform",
	CoreModule,
	fx.Provide(
		NewLogger,
		NewMux,
		NewServer,
	),
	fx.Invoke(
		RunMigrations,
		RegisterHealth,
		func(*http.Server) {}, // force the server and its lifecycle hooks
	),
)

// CLIModule is the platform for dolenctl: Config, the pool and a logger on
// stderr, so stdout carries only command output. No HTTP server and no
// migrations: the server applies them.
var CLIModule = fx.Module("platform",
	CoreModule,
	fx.Provide(NewCLILogger),
)
