package adapters

import (
	"context"
	"errors"
	"time"

	devices "github.com/olehmushka/dolen/backend/internal/devices/domain"
	"github.com/olehmushka/dolen/backend/internal/telemetry/app"
)

// DeviceRegistry is the part of the devices context's *app.Service used here.
type DeviceRegistry interface {
	HomeOf(ctx context.Context, hubID string) (string, error)
	RecordHeartbeat(ctx context.Context, hubID string, at time.Time) error
	RecordNodeSeen(ctx context.Context, hubID, nodeID string, at time.Time) error
}

// Devices adapts the devices registry to app.DeviceRecorder.
type Devices struct {
	DeviceRegistry
}

// NewDevices wraps the devices service.
func NewDevices(r DeviceRegistry) *Devices {
	return &Devices{DeviceRegistry: r}
}

// HomeOf implements app.DeviceRecorder. An unknown hub becomes
// app.ErrUnknownHub, so telemetry does not depend on devices errors.
func (d *Devices) HomeOf(ctx context.Context, hubID string) (string, error) {
	home, err := d.DeviceRegistry.HomeOf(ctx, hubID)
	if errors.Is(err, devices.ErrHubNotFound) {
		return "", app.ErrUnknownHub
	}
	return home, err
}
