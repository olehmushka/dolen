package domain

import (
	"errors"
	"testing"
)

func TestValidateParent(t *testing.T) {
	cases := []struct {
		name   string
		group  GroupID
		chain  []GroupID
		height int
		want   error
	}{
		{"new root group", "", nil, 1, nil},
		{"new group at level 4", "", []GroupID{"c", "b", "a"}, 1, nil},
		{"new group at level 5", "", []GroupID{"d", "c", "b", "a"}, 1, ErrTooDeep},
		{"self parent", "a", []GroupID{"a"}, 1, ErrCycle},
		{"parent is a descendant", "a", []GroupID{"c", "b", "a"}, 3, ErrCycle},
		{"move subtree to level 4", "x", []GroupID{"b", "a"}, 2, nil},
		{"move subtree past level 4", "x", []GroupID{"c", "b", "a"}, 2, ErrTooDeep},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateParent(c.group, c.chain, c.height)
			if !errors.Is(err, c.want) || (c.want == nil && err != nil) {
				t.Fatalf("ValidateParent = %v, want %v", err, c.want)
			}
		})
	}
}

func TestParseGroupID(t *testing.T) {
	if _, err := ParseGroupID("019b2a40-1c2d-7e3f-8a4b-5c6d7e8f9a0b"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "x", "019B2A40-1C2D-7E3F-8A4B-5C6D7E8F9A0B", "019b2a40-1c2d-7e3f-8a4b-5c6d7e8f9a0b'"} {
		if _, err := ParseGroupID(bad); !errors.Is(err, ErrInvalidID) {
			t.Errorf("ParseGroupID(%q) = %v, want ErrInvalidID", bad, err)
		}
	}
}
