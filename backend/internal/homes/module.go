// Package homes is the tenancy bounded context (ADR 0006): homes, the home
// groups that contain them, and the admin commands that create them.
// Devices and device data carry a home_id that refers to a home.
package homes

import (
	"go.uber.org/fx"

	"github.com/olehmushka/dolen/backend/internal/homes/adapters"
	"github.com/olehmushka/dolen/backend/internal/homes/app"
	"github.com/olehmushka/dolen/backend/internal/homes/ports"
	"github.com/olehmushka/dolen/backend/internal/platform"
)

// Module provides *app.Service and the admin commands create-home,
// create-group and list-homes in the fx group platform.AdminCommandsGroup.
// It needs the platform pool.
var Module = fx.Module("homes",
	fx.Provide(
		fx.Annotate(adapters.NewPostgresRepository, fx.As(new(app.Repository))),
		app.NewService,
		func(s *app.Service) ports.Admin { return s },
		command(ports.CreateHomeCommand),
		command(ports.CreateGroupCommand),
		command(ports.ListHomesCommand),
	),
)

func command(f func(ports.Admin) platform.Command) any {
	return fx.Annotate(f, fx.ResultTags(`group:"`+platform.AdminCommandsGroup+`"`))
}
