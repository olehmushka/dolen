// Command dolenctl runs one admin command against the Dolen database and
// exits, e.g. `dolenctl create-home`. Wiring only: each bounded context
// contributes its fx.Module and its commands.
package main

import (
	"os"

	"github.com/olehmushka/dolen/backend/internal/devices"
	"github.com/olehmushka/dolen/backend/internal/homes"
	"github.com/olehmushka/dolen/backend/internal/platform"
)

func main() {
	os.Exit(platform.RunCLI(os.Args[1:], os.Stdout, os.Stderr,
		platform.CLIModule,
		homes.Module,
		devices.CoreModule,
	))
}
