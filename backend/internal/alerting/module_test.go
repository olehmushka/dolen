package alerting

import (
	"testing"

	"go.uber.org/fx"

	"github.com/olehmushka/dolen/backend/internal/devices"
	"github.com/olehmushka/dolen/backend/internal/platform"
	"github.com/olehmushka/dolen/backend/internal/telemetry"
)

// TestModuleGraph checks alerting wires against platform, devices and
// telemetry without starting anything (no database or broker needed).
func TestModuleGraph(t *testing.T) {
	if err := fx.ValidateApp(platform.Module, devices.Module, telemetry.Module, Module); err != nil {
		t.Fatal(err)
	}
}
