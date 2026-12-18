// Package ports holds the homes context's inbound adapters: the admin
// commands that dolenctl runs.
package ports

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/olehmushka/dolen/backend/internal/homes/domain"
	"github.com/olehmushka/dolen/backend/internal/platform"
)

// Admin is the use case the commands call; *app.Service implements it.
type Admin interface {
	CreateHome(ctx context.Context, group domain.GroupID) (domain.HomeID, error)
	CreateGroup(ctx context.Context, parent domain.GroupID) (domain.GroupID, error)
	ListHomes(ctx context.Context) ([]domain.Home, error)
}

// CreateHomeCommand prints the id of a new home.
func CreateHomeCommand(svc Admin) platform.Command {
	return platform.Command{
		Name:  "create-home",
		Usage: "[--group <id>]  create a home, optionally in a home group; prints its id",
		Run: func(ctx context.Context, args []string, out io.Writer) error {
			group, err := parseIDFlag("create-home", "group", args)
			if err != nil {
				return err
			}
			id, err := svc.CreateHome(ctx, group)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(out, id)
			return err
		},
	}
}

// CreateGroupCommand prints the id of a new home group.
func CreateGroupCommand(svc Admin) platform.Command {
	return platform.Command{
		Name:  "create-group",
		Usage: "[--parent <id>]  create a home group, optionally under a parent group; prints its id",
		Run: func(ctx context.Context, args []string, out io.Writer) error {
			parent, err := parseIDFlag("create-group", "parent", args)
			if err != nil {
				return err
			}
			id, err := svc.CreateGroup(ctx, parent)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(out, id)
			return err
		},
	}
}

// ListHomesCommand prints one line per home: its id, a tab, and its group id
// or "-".
func ListHomesCommand(svc Admin) platform.Command {
	return platform.Command{
		Name:  "list-homes",
		Usage: " list homes: <home_id> <group_id or ->, one per line",
		Run: func(ctx context.Context, args []string, out io.Writer) error {
			if len(args) > 0 {
				return fmt.Errorf("%w: list-homes takes no arguments", platform.ErrUsage)
			}
			homes, err := svc.ListHomes(ctx)
			if err != nil {
				return err
			}
			for _, h := range homes {
				group := string(h.Group)
				if group == "" {
					group = "-"
				}
				if _, err := fmt.Fprintf(out, "%s\t%s\n", h.ID, group); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

// parseIDFlag parses args with one optional group id flag. Empty means the
// flag was not given.
func parseIDFlag(cmd, name string, args []string) (domain.GroupID, error) {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	raw := fs.String(name, "", "home group id")
	if err := fs.Parse(args); err != nil {
		return "", fmt.Errorf("%w: %w", platform.ErrUsage, err)
	}
	if fs.NArg() > 0 {
		return "", fmt.Errorf("%w: unexpected argument", platform.ErrUsage)
	}
	if *raw == "" {
		return "", nil
	}
	id, err := domain.ParseGroupID(*raw)
	if errors.Is(err, domain.ErrInvalidID) {
		return "", fmt.Errorf("%w: --%s must be a home group id (lowercase UUID)", platform.ErrUsage, name)
	}
	return id, err
}
