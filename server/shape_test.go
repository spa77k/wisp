package server

import (
	"bufio"
	"compress/gzip"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestShapesMatchVanilla checks deriveShape against vanilla's own
// Block.updateFromNeighbourShapes on random neighbourhoods (tools/genshape).
func TestShapesMatchVanilla(t *testing.T) {
	t.Parallel()
	f, err := os.Open("testdata/shapes.txt.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(zr)
	cases, failures := 0, 0
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 8 {
			t.Fatalf("bad line %q", sc.Text())
		}
		var ids [8]BlockState
		for i, s := range fields {
			v, err := strconv.Atoi(s)
			if err != nil {
				t.Fatal(err)
			}
			ids[i] = BlockState(v)
		}
		around := [6]BlockState(ids[1:7])
		got := deriveShape(ids[0], &around)
		cases++
		if got != ids[7] {
			failures++
			if failures <= 10 {
				t.Errorf("%v around n=%v e=%v s=%v w=%v down=%v up=%v: got %v, vanilla %v",
					ids[0], ids[1], ids[2], ids[3], ids[4], ids[5], ids[6], got, ids[7])
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if cases < 10000 {
		t.Fatalf("only %d cases", cases)
	}
	if failures > 0 {
		t.Fatalf("%d of %d cases differ from vanilla", failures, cases)
	}
}

// TestFenceLineJoinsInAnyOrder sets a line of fences against a wall in a random order: every
// fence ends joined to its neighbours, as if each had been placed last.
func TestFenceLineJoinsInAnyOrder(t *testing.T) {
	s := newTestServer(t, Config{})
	w := s.world
	fence := MustBlock("oak_fence")
	r := rand.New(rand.NewPCG(1, 2))
	for round := range 20 {
		y := 64 + round
		w.SetBlock(-1, y, 0, MustBlock("stone_bricks"))
		xs := r.Perm(10)
		for _, x := range xs {
			w.SetBlock(x, y, 0, fence)
		}
		for x := range 10 {
			b := w.Block(x, y, 0)
			west, _ := b.Property("west")
			east, _ := b.Property("east")
			north, _ := b.Property("north")
			if west != "true" || east != strconv.FormatBool(x < 9) || north != "false" {
				t.Fatalf("order %v: fence at x=%d is %v", xs, x, b)
			}
		}
	}
	// Taking a fence away opens the rails that led to it.
	w.SetBlock(5, 64, 0, Air)
	if east, _ := w.Block(4, 64, 0).Property("east"); east != "false" {
		t.Errorf("fence beside a removed one: %v", w.Block(4, 64, 0))
	}
	if west, _ := w.Block(6, 64, 0).Property("west"); west != "false" {
		t.Errorf("fence beside a removed one: %v", w.Block(6, 64, 0))
	}
}

// TestSetBlockDerivesShapes covers each kind of derived shape once in a world.
func TestSetBlockDerivesShapes(t *testing.T) {
	s := newTestServer(t, Config{})
	w := s.world
	// A pane between two glass blocks joins both.
	w.SetBlock(0, 64, 0, MustBlock("glass"))
	w.SetBlock(2, 64, 0, MustBlock("glass"))
	w.SetBlock(1, 64, 0, MustBlock("glass_pane"))
	if got := w.Block(1, 64, 0); got != MustBlock("glass_pane[east=true,west=true]") {
		t.Errorf("pane = %v", got)
	}
	// A straight wall with a full block above it is tall and has no post.
	w.SetBlock(10, 64, 0, MustBlock("cobblestone_wall"))
	w.SetBlock(12, 64, 0, MustBlock("cobblestone_wall"))
	w.SetBlock(11, 64, 0, MustBlock("cobblestone_wall"))
	w.SetBlock(11, 65, 0, MustBlock("stone"))
	if got := w.Block(11, 64, 0); got != MustBlock("cobblestone_wall[east=tall,west=tall,up=false]") {
		t.Errorf("wall = %v", got)
	}
	// A gate between two walls sits in the wall.
	w.SetBlock(20, 64, 0, MustBlock("cobblestone_wall"))
	w.SetBlock(22, 64, 0, MustBlock("cobblestone_wall"))
	w.SetBlock(21, 64, 0, MustBlock("oak_fence_gate[facing=north]"))
	if in, _ := w.Block(21, 64, 0).Property("in_wall"); in != "true" {
		t.Errorf("gate = %v", w.Block(21, 64, 0))
	}
	// Two stairs at right angles make a corner.
	w.SetBlock(30, 64, 0, MustBlock("oak_stairs[facing=north]"))
	w.SetBlock(30, 64, -1, MustBlock("oak_stairs[facing=west]"))
	if shape, _ := w.Block(30, 64, 0).Property("shape"); shape != "outer_left" {
		t.Errorf("stair = %v", w.Block(30, 64, 0))
	}
	// Grass under snow is snowy, and stops being snowy when the snow goes.
	w.SetBlock(40, 64, 0, MustBlock("grass_block"))
	w.SetBlock(40, 65, 0, MustBlock("snow"))
	if snowy, _ := w.Block(40, 64, 0).Property("snowy"); snowy != "true" {
		t.Errorf("grass under snow = %v", w.Block(40, 64, 0))
	}
	w.SetBlock(40, 65, 0, Air)
	if snowy, _ := w.Block(40, 64, 0).Property("snowy"); snowy != "false" {
		t.Errorf("grass without snow = %v", w.Block(40, 64, 0))
	}
	// A block across a section edge updates the fence in the next section.
	w.SetBlock(15, 80, 0, MustBlock("oak_fence"))
	w.SetBlock(16, 80, 0, MustBlock("stone"))
	if east, _ := w.Block(15, 80, 0).Property("east"); east != "true" {
		t.Errorf("fence at a section edge = %v", w.Block(15, 80, 0))
	}
}

// TestDerivedCount keeps the per-section count of derived blocks right.
func TestDerivedCount(t *testing.T) {
	s := newTestServer(t, Config{})
	w := s.world
	w.Fill(0, 64, 0, 15, 64, 15, MustBlock("oak_fence"))
	c := w.chunks[chunkPos{0, 0}]
	if c.derived[8] != 256 {
		t.Fatalf("derived = %d after filling 256 fences", c.derived[8])
	}
	w.Fill(0, 64, 0, 15, 64, 15, MustBlock("stone"))
	if c.derived[8] != 0 {
		t.Fatalf("derived = %d after replacing them", c.derived[8])
	}
}

func BenchmarkSetBlockClear(b *testing.B) {
	s, err := NewTestServer(Config{})
	if err != nil {
		b.Fatal(err)
	}
	w := s.World()
	stone := MustBlock("stone")
	for i := 0; i < b.N; i++ {
		w.Fill(0, 64, 0, 63, 79, 63, stone)
		w.Fill(0, 64, 0, 63, 79, 63, Air)
	}
}
