package server

import "testing"

func TestBlockProperties(t *testing.T) {
	t.Parallel()
	st := MustBlock("oak_stairs[facing=east,half=bottom,shape=straight,waterlogged=false]")
	if got := st.String(); got != "oak_stairs[facing=east,half=bottom,shape=straight,waterlogged=false]" {
		t.Fatalf("String = %s", got)
	}
	if v, _ := st.Property("facing"); v != "east" {
		t.Fatalf("facing = %s", v)
	}
	north, ok := st.With("facing", "north")
	if !ok || north.String() != "oak_stairs[facing=north,half=bottom,shape=straight,waterlogged=false]" {
		t.Fatalf("With = %s", north)
	}
	if MustBlock("oak_stairs") != MustBlock("oak_stairs[]") {
		t.Fatal("empty properties should give the default state")
	}
	if _, ok := Block("oak_stairs[facing=up]"); ok {
		t.Fatal("bad value accepted")
	}
	if _, ok := Block("stone[facing=north]"); ok {
		t.Fatal("bad property accepted")
	}
	if MustBlock("stone").Name() != "stone" || Air.Name() != "air" {
		t.Fatal("Name")
	}
	// every state round-trips through its string form
	for _, b := range blocksByID {
		for s := b.min; s <= b.max; s++ {
			if got := MustBlock(s.String()); got != s {
				t.Fatalf("%d -> %s -> %d", s, s.String(), got)
			}
		}
	}
}
