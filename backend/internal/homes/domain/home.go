// Package domain holds the tenancy model (ADR 0006): homes and the home
// groups that contain them, and the nesting rules for groups. It imports
// nothing from outer layers.
package domain

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// MaxDepth is the deepest nesting of home groups: a root group is level 1.
const MaxDepth = 4

var (
	// ErrInvalidID means an id is not a lowercase UUID.
	ErrInvalidID = errors.New("invalid id")
	// ErrGroupNotFound means no home group has that id.
	ErrGroupNotFound = errors.New("home group not found")
	// ErrCycle means a parent link would make a group its own ancestor.
	ErrCycle = errors.New("home group parent makes a cycle")
	// ErrTooDeep means a parent link would nest groups deeper than MaxDepth.
	ErrTooDeep = errors.New("home groups nested too deep")
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// HomeID is the UUIDv7 of a home, the tenant.
type HomeID string

// GroupID is the UUIDv7 of a home group.
type GroupID string

// ParseGroupID validates s as a lowercase UUID.
func ParseGroupID(s string) (GroupID, error) {
	if !uuidPattern.MatchString(s) {
		return "", fmt.Errorf("home group id: %w", ErrInvalidID)
	}
	return GroupID(s), nil
}

// Home is a tenant: one house or flat. Group is empty when the home is in
// no home group. A home has no name or address (checklist P1).
type Home struct {
	ID    HomeID
	Group GroupID
}

// ValidateParent checks that group may hang under the parent whose chain is
// parentChain: the parent first, then its ancestors up to the root.
// subtreeHeight counts the levels of group and its descendants (1 for a
// group with no children). Pass an empty group for a new group.
func ValidateParent(group GroupID, parentChain []GroupID, subtreeHeight int) error {
	if group != "" && slices.Contains(parentChain, group) {
		return ErrCycle
	}
	if len(parentChain)+subtreeHeight > MaxDepth {
		return fmt.Errorf("%w: at most %d levels", ErrTooDeep, MaxDepth)
	}
	return nil
}
