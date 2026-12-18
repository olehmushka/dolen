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
	"github.com/olehmushka/dolen/backend/internal/platform"
)

// CoreModule provides *app.Service and the admin command add-hub in the fx
// group platform.AdminCommandsGroup. It needs only the platform pool, so
// dolenctl uses it. The server uses Module.
var CoreModule = fx.Module("devices-core",
	fx.Provide(
		fx.Annotate(adapters.NewPostgresHubRepository, fx.As(new(app.HubRepository))),
		app.NewService,
		func(s *app.Service) ports.Admin { return s },
		fx.Annotate(ports.AddHubCommand, fx.ResultTags(`group:"`+platform.AdminCommandsGroup+`"`)),
	),
)

// Module is CoreModule plus GET /hubs on the platform mux. Other contexts depend on it through
// interfaces declared in their own app layer, e.g. telemetry calls
// RecordHeartbeat and RecordNodeSeen, alerting calls LastSeen; bind with
// fx.Annotate(func(s *app.Service) *app.Service { return s }, fx.As(new(X))).
var Module = fx.Module("devices",
	CoreModule,
	fx.Invoke(
		func(mux *http.ServeMux, svc *app.Service, log *slog.Logger) {
			ports.RegisterHTTP(mux, svc, log)
		},
	),
)
