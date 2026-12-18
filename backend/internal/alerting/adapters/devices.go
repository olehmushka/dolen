package adapters

import (
	"context"
	"fmt"
	"time"

	"github.com/olehmushka/dolen/backend/internal/alerting/app"
	devices "github.com/olehmushka/dolen/backend/internal/devices/domain"
)

// HubLister is the part of the devices context's *app.Service used here.
type HubLister interface {
	ListHubs(ctx context.Context) ([]*devices.Hub, error)
}

// DevicesLastSeen adapts the devices registry to app.HubsLastSeen.
type DevicesLastSeen struct {
	hubs HubLister
}

// NewDevicesLastSeen wraps the devices service.
func NewDevicesLastSeen(hubs HubLister) *DevicesLastSeen {
	return &DevicesLastSeen{hubs: hubs}
}

// LastSeenAll implements app.HubsLastSeen.
func (d *DevicesLastSeen) LastSeenAll(ctx context.Context) (map[string]app.HubSeen, error) {
	hubs, err := d.hubs.ListHubs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list hubs: %w", err)
	}
	out := make(map[string]app.HubSeen, len(hubs))
	for _, h := range hubs {
		out[string(h.ID())] = app.HubSeen{HomeID: h.HomeID(), At: h.LastSeen()}
	}
	return out, nil
}

// SystemClock is the real app.Clock.
type SystemClock struct{}

// Now returns the current UTC time.
func (SystemClock) Now() time.Time { return time.Now().UTC() }
