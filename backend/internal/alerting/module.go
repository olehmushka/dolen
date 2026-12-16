// Package alerting is the alert rules bounded context: it opens an alert
// when a hub's internet is down longer than the threshold or a power node
// loses mains, resolves it on recovery, logs every change and lists alerts
// over HTTP. Notifications come in M2.
package alerting

import (
	"context"
	"log/slog"
	"net/http"
	"sync"

	"go.uber.org/fx"

	"github.com/olehmushka/dolen/backend/internal/alerting/adapters"
	"github.com/olehmushka/dolen/backend/internal/alerting/app"
	"github.com/olehmushka/dolen/backend/internal/alerting/ports"
	devicesapp "github.com/olehmushka/dolen/backend/internal/devices/app"
	"github.com/olehmushka/dolen/backend/internal/telemetry"
	telemetryapp "github.com/olehmushka/dolen/backend/internal/telemetry/app"
)

// Module provides *app.Service, joins it to the telemetry event handlers,
// runs the periodic evaluation and mounts GET /alerts. It needs platform
// and devices in the graph.
var Module = fx.Module("alerting",
	fx.Provide(
		LoadConfig,
		fx.Annotate(adapters.NewPostgresRepository, fx.As(new(app.Repository))),
		fx.Annotate(
			func(s *devicesapp.Service) *adapters.DevicesLastSeen { return adapters.NewDevicesLastSeen(s) },
			fx.As(new(app.HubsLastSeen)),
		),
		fx.Annotate(func() adapters.SystemClock { return adapters.SystemClock{} }, fx.As(new(app.Clock))),
		app.NewService,
		fx.Annotate(
			func(s *app.Service) *app.Service { return s },
			fx.As(new(telemetryapp.EventHandler)),
			fx.ResultTags(`group:"`+telemetry.EventHandlersGroup+`"`),
		),
	),
	fx.Invoke(
		func(mux *http.ServeMux, svc *app.Service, log *slog.Logger) {
			ports.RegisterHTTP(mux, svc, log)
		},
		runEvaluator,
	),
)

// runEvaluator restores open alerts at start, after migrations, then ticks
// in the background until stop.
func runEvaluator(lc fx.Lifecycle, svc *app.Service, log *slog.Logger) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	lc.Append(fx.Hook{
		OnStart: func(startCtx context.Context) error {
			if err := svc.Restore(startCtx); err != nil {
				return err
			}
			wg.Go(func() { svc.Run(ctx) })
			log.Info("alert evaluator started")
			return nil
		},
		OnStop: func(context.Context) error {
			cancel()
			wg.Wait()
			return nil
		},
	})
}
