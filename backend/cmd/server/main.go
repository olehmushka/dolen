// Command server runs the Dolen backend. Wiring only: each bounded context
// contributes one fx.Module.
package main

import (
	"os"

	"go.uber.org/fx"

	"github.com/olehmushka/dolen/backend/internal/alerting"
	"github.com/olehmushka/dolen/backend/internal/devices"
	"github.com/olehmushka/dolen/backend/internal/platform"
	"github.com/olehmushka/dolen/backend/internal/telemetry"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "-healthcheck" {
		os.Exit(platform.Probe())
	}
	fx.New(
		fx.WithLogger(platform.NewFxLogger),
		platform.Module,
		devices.Module,
		telemetry.Module,
		alerting.Module,
	).Run()
}
