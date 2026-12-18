package devices

import (
	"testing"

	"go.uber.org/fx"

	"github.com/olehmushka/dolen/backend/internal/platform"
)

// TestModuleGraph checks the devices module wires against platform's
// providers without starting anything (no database needed).
func TestModuleGraph(t *testing.T) {
	if err := fx.ValidateApp(platform.Module, Module); err != nil {
		t.Fatal(err)
	}
}

// TestCoreModuleGraph checks that dolenctl can use CoreModule: the CLI
// platform has no HTTP mux.
func TestCoreModuleGraph(t *testing.T) {
	if err := fx.ValidateApp(platform.CLIModule, CoreModule); err != nil {
		t.Fatal(err)
	}
}
