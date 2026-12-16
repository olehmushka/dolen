package telemetry

import (
	"testing"

	"go.uber.org/fx"

	"github.com/olehmushka/dolen/backend/internal/devices"
	"github.com/olehmushka/dolen/backend/internal/platform"
)

// TestModuleGraph checks telemetry wires against platform and devices
// without starting anything (no database or broker needed).
func TestModuleGraph(t *testing.T) {
	if err := fx.ValidateApp(platform.Module, devices.Module, Module); err != nil {
		t.Fatal(err)
	}
}
