package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

const testHome = "019b2a40-1c2d-7e3f-8a4b-5c6d7e8f9a0b"

func TestParseID(t *testing.T) {
	tests := []struct {
		in string
		ok bool
	}{
		{"hub-7f3a9c", true},
		{"0", true},
		{strings.Repeat("a", 63), true},
		{strings.Repeat("a", 64), false},
		{"", false},
		{"Hub-1", false},
		{"-hub", false},
		{"hub_1", false},
		{"hub/1", false},
		{"hub 1", false},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			_, herr := ParseHubID(tt.in)
			_, nerr := ParseNodeID(tt.in)
			for _, err := range []error{herr, nerr} {
				if tt.ok && err != nil {
					t.Fatalf("unexpected err: %v", err)
				}
				if !tt.ok && !errors.Is(err, ErrInvalidID) {
					t.Fatalf("err = %v, want ErrInvalidID", err)
				}
			}
		})
	}
}

func TestHubSeenOnlyMovesForward(t *testing.T) {
	h := NewHub("hub-1", testHome, t0)
	h.Seen(t0.Add(time.Minute))
	h.Seen(t0.Add(30 * time.Second)) // late replay
	if got, want := h.LastSeen(), t0.Add(time.Minute); !got.Equal(want) {
		t.Fatalf("last seen = %v, want %v", got, want)
	}
	if !h.FirstSeen().Equal(t0) {
		t.Fatalf("first seen = %v, want %v", h.FirstSeen(), t0)
	}
}

func TestHubStoresUTC(t *testing.T) {
	kyiv := time.FixedZone("EET", 2*3600)
	h := NewHub("hub-1", testHome, t0.In(kyiv))
	if h.LastSeen().Location() != time.UTC {
		t.Fatalf("location = %v, want UTC", h.LastSeen().Location())
	}
}

func TestNodeSeen(t *testing.T) {
	h := NewHub("hub-1", testHome, t0)
	h.NodeSeen("node-b", t0.Add(time.Minute))
	h.NodeSeen("node-a", t0.Add(2*time.Minute))
	h.NodeSeen("node-b", t0.Add(3*time.Minute))
	h.NodeSeen("node-b", t0.Add(90*time.Second)) // late replay

	nodes := h.Nodes()
	if len(nodes) != 2 || nodes[0].ID != "node-a" || nodes[1].ID != "node-b" {
		t.Fatalf("nodes = %+v, want node-a, node-b", nodes)
	}
	b := nodes[1]
	if !b.FirstSeen.Equal(t0.Add(time.Minute)) || !b.LastSeen.Equal(t0.Add(3*time.Minute)) {
		t.Fatalf("node-b = %+v", b)
	}
	if !h.LastSeen().Equal(t0.Add(3 * time.Minute)) {
		t.Fatalf("hub last seen = %v, want node's time", h.LastSeen())
	}
}

func TestNodesReturnsCopy(t *testing.T) {
	h := NewHub("hub-1", testHome, t0)
	h.NodeSeen("node-a", t0)
	h.Nodes()[0].ID = "changed"
	if h.Nodes()[0].ID != "node-a" {
		t.Fatal("Nodes leaks internal slice")
	}
}
