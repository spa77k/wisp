package spleef

import (
	"slices"
	"testing"

	"github.com/spa77k/wisp/server"
)

func newGame(t *testing.T) (*server.TestServer, *Spleef) {
	t.Helper()
	g := New()
	ts, err := server.NewTestServer(server.Config{ViewDistance: 4}, g)
	if err != nil {
		t.Fatal(err)
	}
	return ts, g
}

func TestFloorBuilt(t *testing.T) {
	ts, g := newGame(t)
	w := ts.World()
	for _, c := range [][3]int{{floorMin, floorY, floorMin}, {floorMax, floorY, floorMax}, {0, floorY, 0}} {
		if w.Block(c[0], c[1], c[2]) != g.snow {
			t.Errorf("no snow at %v", c)
		}
	}
	for _, c := range [][3]int{{floorMax + 1, floorY, 0}, {0, floorY + 1, 0}, {0, floorY - 1, 0}} {
		if w.Block(c[0], c[1], c[2]) != server.Air {
			t.Errorf("unexpected block at %v", c)
		}
	}
}

func TestDigBreaksFloorOnStart(t *testing.T) {
	ts, g := newGame(t)
	p := ts.Join("A")
	ts.Dig(p, 0, floorY, 0, server.DigCancelled)
	if ts.World().Block(0, floorY, 0) != g.snow {
		t.Fatal("broke on a cancelled dig")
	}
	ts.Dig(p, 0, floorY, 0, server.DigStarted)
	if ts.World().Block(0, floorY, 0) != server.Air {
		t.Fatal("did not break when digging started")
	}
	ts.Dig(p, 30, floorY, 0, server.DigStarted) // outside the floor: nothing happens
	ts.Dig(p, 0, floorY+1, 0, server.DigStarted)
}

func TestFallReturnsToSpawn(t *testing.T) {
	ts, _ := newGame(t)
	a := ts.Join("A")
	b := ts.Join("B")
	ts.Messages(b)
	ts.Move(a, 3, 39, 4)
	if l := a.Location(); l.X != 0.5 || l.Y != floorY+1 || l.Z != 0.5 {
		t.Fatalf("not back at spawn: %+v", l)
	}
	if msgs := ts.Messages(b); !slices.Contains(msgs, "A fell") {
		t.Fatalf("no fell message: %q", msgs)
	}
	ts.Move(a, 3, 41, 4)
	if l := a.Location(); l.X != 3 {
		t.Fatalf("a move above the limit was undone: %+v", l)
	}
}

func TestFloorRestored(t *testing.T) {
	ts, g := newGame(t)
	p := ts.Join("A")
	ts.Dig(p, 5, floorY, 5, server.DigStarted)
	ts.Tick(restoreTicks - 1)
	if ts.World().Block(5, floorY, 5) != server.Air {
		t.Fatal("restored too early")
	}
	ts.Tick(1)
	if ts.World().Block(5, floorY, 5) != g.snow {
		t.Fatal("not restored after two minutes")
	}
}
