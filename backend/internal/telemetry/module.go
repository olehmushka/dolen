// Package telemetry is the ingest bounded context: it receives v0 messages
// from MQTT, validates them, stores each msg_id once and raises domain events
// for alerting.
package telemetry

import (
	"go.uber.org/fx"

	devicesapp "github.com/olehmushka/dolen/backend/internal/devices/app"
	"github.com/olehmushka/dolen/backend/internal/telemetry/adapters"
	"github.com/olehmushka/dolen/backend/internal/telemetry/app"
	"github.com/olehmushka/dolen/backend/internal/telemetry/ports"
)

// EventHandlersGroup is the fx value group of app.EventHandler. A context
// that reacts to telemetry (alerting, #14) provides into it:
//
//	fx.Provide(fx.Annotate(NewX, fx.As(new(telemetryapp.EventHandler)),
//		fx.ResultTags(`group:"telemetry_event_handlers"`)))
const EventHandlersGroup = "telemetry_event_handlers"

// Module provides *app.Service and starts the MQTT subscriber. It needs
// platform (pool, logger) and devices (*devices/app.Service) in the graph.
var Module = fx.Module("telemetry",
	fx.Provide(
		fx.Annotate(adapters.NewPostgresRepository, fx.As(new(app.Repository))),
		fx.Annotate(
			func(s *devicesapp.Service) *adapters.Devices { return adapters.NewDevices(s) },
			fx.As(new(app.DeviceRecorder)),
		),
		fx.Annotate(app.NewService, fx.ParamTags(``, ``, `group:"`+EventHandlersGroup+`"`)),
		ports.LoadMQTTConfig,
	),
	fx.Invoke(ports.RegisterMQTT),
)
