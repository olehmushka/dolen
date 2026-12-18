package homes

import (
	"testing"

	"go.uber.org/fx"

	"github.com/olehmushka/dolen/backend/internal/platform"
)

// TestModuleGraph checks homes wires against the CLI platform without
// starting anything (no database needed).
func TestModuleGraph(t *testing.T) {
	if err := fx.ValidateApp(platform.CLIModule, Module); err != nil {
		t.Fatal(err)
	}
}
