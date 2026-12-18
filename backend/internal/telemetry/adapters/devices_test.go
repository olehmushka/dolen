package adapters

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	devices "github.com/olehmushka/dolen/backend/internal/devices/domain"
	"github.com/olehmushka/dolen/backend/internal/telemetry/app"
)

type stubRegistry struct{ err error }

func (s stubRegistry) HomeOf(context.Context, string) (string, error) { return "home", s.err }
func (stubRegistry) RecordHeartbeat(context.Context, string, time.Time) error {
	return nil
}
func (stubRegistry) RecordNodeSeen(context.Context, string, string, time.Time) error {
	return nil
}

func TestDevicesHomeOfMapsUnknownHub(t *testing.T) {
	ctx := context.Background()
	notFound := NewDevices(stubRegistry{err: fmt.Errorf("home of hub x: %w", devices.ErrHubNotFound)})
	if _, err := notFound.HomeOf(ctx, "x"); !errors.Is(err, app.ErrUnknownHub) {
		t.Fatalf("err = %v, want ErrUnknownHub", err)
	}
	down := errors.New("db down")
	if _, err := NewDevices(stubRegistry{err: down}).HomeOf(ctx, "x"); !errors.Is(err, down) || errors.Is(err, app.ErrUnknownHub) {
		t.Fatalf("err = %v, want db error", err)
	}
	if home, err := NewDevices(stubRegistry{}).HomeOf(ctx, "x"); err != nil || home != "home" {
		t.Fatalf("HomeOf = %q, %v", home, err)
	}
}
