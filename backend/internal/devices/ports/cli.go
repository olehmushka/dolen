package ports

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/olehmushka/dolen/backend/internal/devices/domain"
	"github.com/olehmushka/dolen/backend/internal/platform"
)

// Admin is the use case the devices commands call; *app.Service implements it.
type Admin interface {
	AddHub(ctx context.Context, hubID, homeID string, at time.Time) (bool, error)
}

// AddHubCommand adds a hub to a home without pairing. It is for the dev
// stack and tests; pairing (row F, claim) replaces it. It prints the hub id.
// It runs again without harm when the hub is already in that home.
func AddHubCommand(svc Admin) platform.Command {
	return platform.Command{
		Name:  "add-hub",
		Usage: "--home <home_id> <hub_id>  add a hub (lowercase UUIDv7) to a home without pairing; dev and tests only",
		Run: func(ctx context.Context, args []string, out io.Writer) error {
			fs := flag.NewFlagSet("add-hub", flag.ContinueOnError)
			fs.SetOutput(io.Discard)
			home := fs.String("home", "", "home id")
			if err := fs.Parse(args); err != nil {
				return fmt.Errorf("%w: %w", platform.ErrUsage, err)
			}
			if *home == "" || fs.NArg() != 1 {
				return fmt.Errorf("%w: add-hub needs --home <home_id> and one hub id", platform.ErrUsage)
			}
			_, err := svc.AddHub(ctx, fs.Arg(0), *home, time.Now())
			if errors.Is(err, domain.ErrInvalidID) {
				return fmt.Errorf("%w: %w", platform.ErrUsage, err)
			}
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(out, fs.Arg(0))
			return err
		},
	}
}
