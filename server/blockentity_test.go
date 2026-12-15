package server

import (
	"encoding/json"
	"testing"
)

type blockEntityRecorder struct{ changes [][3]int }

func (*blockEntityRecorder) Name() string { return "record" }
func (r *blockEntityRecorder) OnBlockEntityChange(x, y, z int) {
	r.changes = append(r.changes, [3]int{x, y, z})
}

func TestBlockEntityLifecycle(t *testing.T) {
	r := &blockEntityRecorder{}
	ts, err := NewTestServer(Config{}, r)
	if err != nil {
		t.Fatal(err)
	}
	w := ts.World()
	if _, ok := w.BlockEntity(1, 2, 3); ok {
		t.Fatal("air has block entity")
	}
	w.SetBlock(1, 2, 3, MustBlock("copper_chest"))
	e, ok := w.BlockEntity(1, 2, 3)
	if !ok || e.Kind != "chest" || len(e.Items) != 27 {
		t.Fatalf("unexpected chest: %+v", e)
	}
	if !w.SetBlockEntity(1, 2, 3, e) || len(r.changes) != 0 {
		t.Fatal("default inventory triggered change")
	}
	e.Items[3] = NewItem("diamond", 2).WithTag("a", "b").WithName(Translate("x", Text("y"))).WithGlint(true)
	e.Data["key"] = "value"
	if !w.SetBlockEntity(1, 2, 3, e) || !w.SetBlockEntity(1, 2, 3, e) || len(r.changes) != 1 || r.changes[0] != [3]int{1, 2, 3} {
		t.Fatalf("changes: %v", r.changes)
	}
	e.Items[3].Tags["a"] = "edited"
	e.Items[3].Name["with"].([]any)[0].(Component)["text"] = "edited"
	*e.Items[3].Glint = false
	e.Data["key"] = "edited"
	w.SetBlock(1, 2, 3, MustBlock("exposed_copper_chest[facing=east]"))
	got, _ := w.BlockEntity(1, 2, 3)
	if got.Items[3].Tag("a") != "b" || got.Data["key"] != "value" || !*got.Items[3].Glint || got.Items[3].Name["with"].([]any)[0].(Component)["text"] != "y" {
		t.Fatal("inventory or metadata changed")
	}
	got.Items[3].Count = 4
	w.SetBlock(1, 2, 3, MustBlock("exposed_copper_chest[facing=south]"))
	again, _ := w.BlockEntity(1, 2, 3)
	if again.Items[3].Count != 2 {
		t.Fatal("reader mutated inventory")
	}
	w.SetBlock(1, 2, 3, MustBlock("chest"))
	empty, _ := w.BlockEntity(1, 2, 3)
	if !empty.Items[3].IsEmpty() {
		t.Fatal("new chest inherited inventory")
	}
	w.SetBlock(1, 2, 3, MustBlock("hopper"))
	if w.SetBlockEntity(1, 2, 3, e) || w.SetBlockEntity(1, 2, 3, BlockEntity{Kind: "hopper"}) {
		t.Fatal("invalid entity accepted")
	}
	h, _ := w.BlockEntity(1, 2, 3)
	h.Items[0] = NewItem("stone", 1)
	w.SetBlockEntity(1, 2, 3, h)
	w.SetBlock(1, 2, 3, Air)
	if _, ok := w.BlockEntity(1, 2, 3); ok {
		t.Fatal("stale entity after removal")
	}
}

func TestBlockEntitySnapshotJSON(t *testing.T) {
	ts, err := NewTestServer(Config{})
	if err != nil {
		t.Fatal(err)
	}
	w := ts.World()
	w.SetBlock(-33, 70, 14, MustBlock("hopper"))
	e, _ := w.BlockEntity(-33, 70, 14)
	e.Items[1] = NewItem("ender_pearl", 4)
	e.Data["cooldown"] = "8"
	w.SetBlockEntity(-33, 70, 14, e)
	snap := w.Snapshot()
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	snap.BlockEntities[0].Entity.Data["cooldown"] = "0"
	if live, _ := w.BlockEntity(-33, 70, 14); live.Data["cooldown"] != "8" {
		t.Fatal("snapshot aliases world")
	}
	var decoded WorldSnapshot
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	w.Restore(WorldSnapshot{})
	w.Restore(decoded)
	decoded.BlockEntities[0].Entity.Items[1].Count = 99
	restored, _ := w.BlockEntity(-33, 70, 14)
	i := restored.Items[1]
	if restored.Data["cooldown"] != "8" || i.Type.Name() != "ender_pearl" || i.Count != 4 || i.MaxStackSize() != 16 {
		t.Fatalf("wrong restored item: %+v", i)
	}
	i.MaxStack = 8
	if i.MaxStackSize() != 8 {
		t.Fatal("stack override ignored")
	}
	decoded.BlockEntities[0].Entity.Kind = "chest"
	w.Restore(decoded)
	if len(w.Snapshot().BlockEntities) != 0 {
		t.Fatal("mismatched entity restored")
	}
}

func TestBlockEntityKinds(t *testing.T) {
	found := map[string]bool{}
	for name, b := range blocks {
		kind := b.def.BlockEntityKind()
		if kind == "" {
			continue
		}
		if defaultVersion.id("block_entity_type", kind) < 0 {
			t.Errorf("unknown entity kind %q for %s", kind, name)
		}
		found[kind] = true
	}
	for _, kind := range defaultVersion.idTables()["block_entity_type"].names {
		if !found[kind] {
			t.Errorf("no block for %s", kind)
		}
	}
	for _, name := range []string{"piston", "piston_head", "stone", "bookshelf"} {
		if MustBlock(name).BlockEntityKind() != "" {
			t.Errorf("%s has unexpected entity", name)
		}
	}
}
