// Package devices is the hub and node registry bounded context: which hubs
// and power nodes exist and when each was last heard from.
package devices

import (
	"log/slog"
	"net/http"

	"go.uber.org/fx"

	"github.com/olehmushka/dolen/backend/internal/devices/adapters"
	"github.com/olehmushka/dolen/backend/internal/devices/app"
	"github.com/olehmushka/dolen/backend/internal/devices/ports"
)

// Module provides *app.Service. Other contexts depend on it through
// interfaces declared in their own app layer, e.g. telemetry calls
// RecordHeartbeat and RecordNodeSeen, alerting calls LastSeen; bind with
// fx.Annotate(func(s *app.Service) *app.Service { return s }, fx.As(new(X))).
var Module = fx.Module("devices",
	fx.Provide(
		fx.Annotate(adapters.NewPostgresHubRepository, fx.As(new(app.HubRepository))),
		app.NewService,
	),
	fx.Invoke(
		func(mux *http.ServeMux, svc *app.Service, log *slog.Logger) {
			ports.RegisterHTTP(mux, svc, log)
		},
	),
)
