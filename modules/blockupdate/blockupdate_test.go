package blockupdate

import (
	"testing"

	"github.com/spa77k/wisp/modules/worldsave"
	"github.com/spa77k/wisp/server"
)

func newTest(t *testing.T, opt Options) (*server.TestServer, *Module) {
	t.Helper()
	m := New(opt)
	ts, err := server.NewTestServer(server.Config{ViewDistance: 4}, m)
	if err != nil {
		t.Fatal(err)
	}
	return ts, m
}

func block(t *testing.T, w *server.World, name string) server.BlockState {
	t.Helper()
	b, ok := server.Block(name)
	if !ok {
		t.Fatalf("unknown block %q", name)
	}
	return b
}

func TestWaterFlowsAndDries(t *testing.T) {
	ts, _ := newTest(t, DefaultOptions())
	w := ts.World()
	floor := block(t, w, "stone")
	w.Fill(-8, 63, -8, 8, 63, 8, floor)
	source := block(t, w, "water[level=0]")
	w.SetBlock(0, 64, 0, source)
	ts.Tick(5)
	if got := w.Block(1, 64, 0); got != block(t, w, "water[level=1]") {
		t.Fatalf("next to source = %v", got)
	}
	if got := w.Block(2, 64, 0); got != server.Air {
		t.Fatalf("two blocks away too early = %v", got)
	}
	ts.Tick(5)
	if got := w.Block(2, 64, 0); got != block(t, w, "water[level=2]") {
		t.Fatalf("two blocks away = %v", got)
	}
	if got := w.Block(0, 64, 1); got != block(t, w, "water[level=1]") {
		t.Fatalf("sideways = %v", got)
	}
	// Remove the source: everything that flowed from it dries up.
	w.SetBlock(0, 64, 0, server.Air)
	ts.Tick(100)
	for _, p := range [][3]int{{1, 64, 0}, {2, 64, 0}, {0, 64, 1}} {
		if got := w.Block(p[0], p[1], p[2]); got != server.Air {
			t.Fatalf("water left at %v: %v", p, got)
		}
	}
}

func TestWaterFlowsDown(t *testing.T) {
	ts, _ := newTest(t, DefaultOptions())
	w := ts.World()
	w.SetBlock(0, 70, 0, block(t, w, "water[level=0]"))
	ts.Tick(5)
	if got := w.Block(0, 69, 0); got != block(t, w, "water[level=1]") {
		t.Fatalf("below source = %v", got)
	}
}

func TestLavaSpreadsOnlyThreeBlocks(t *testing.T) {
	ts, _ := newTest(t, DefaultOptions())
	w := ts.World()
	w.Fill(-8, 63, -8, 8, 63, 8, block(t, w, "stone"))
	w.SetBlock(0, 64, 0, block(t, w, "lava[level=0]"))
	ts.Tick(20)
	if got := w.Block(1, 64, 0); got != block(t, w, "lava[level=1]") {
		t.Fatalf("lava next to source = %v", got)
	}
	ts.Tick(200)
	if got := w.Block(3, 64, 0); got != block(t, w, "lava[level=3]") {
		t.Fatalf("lava three blocks away = %v", got)
	}
	if got := w.Block(4, 64, 0); got != server.Air {
		t.Fatalf("lava spread four blocks: %v", got)
	}
}

func TestSandFalls(t *testing.T) {
	ts, _ := newTest(t, DefaultOptions())
	w := ts.World()
	w.SetBlock(0, 60, 0, block(t, w, "stone"))
	w.SetBlock(0, 65, 0, block(t, w, "sand"))
	ts.Tick(20)
	if got := w.Block(0, 61, 0); got != block(t, w, "sand") {
		t.Fatalf("sand did not land: %v", got)
	}
	if got := w.Block(0, 65, 0); got != server.Air {
		t.Fatalf("sand still above: %v", got)
	}
	// Removing the support lets it fall again.
	w.SetBlock(0, 61, 0, server.Air)
	w.SetBlock(0, 64, 0, block(t, w, "stone"))
	w.SetBlock(0, 65, 0, block(t, w, "sand"))
	w.SetBlock(0, 64, 0, server.Air)
	ts.Tick(20)
	if got := w.Block(0, 61, 0); got != block(t, w, "sand") {
		t.Fatalf("sand did not fall after support removal: %v", got)
	}
}

func TestCropsGrow(t *testing.T) {
	ts, _ := newTest(t, DefaultOptions())
	w := ts.World()
	w.SetBlock(0, 64, 0, block(t, w, "wheat[age=0]"))
	ts.Tick(400)
	got := w.Block(0, 64, 0)
	if got.Name() != "wheat" {
		t.Fatalf("crop disappeared: %v", got)
	}
	age, _ := got.Property("age")
	if age == "0" {
		t.Fatalf("crop did not grow: %v", got)
	}
}

func TestCropsDisabled(t *testing.T) {
	opt := DefaultOptions()
	opt.Crops = false
	ts, _ := newTest(t, opt)
	w := ts.World()
	w.SetBlock(0, 64, 0, block(t, w, "wheat[age=0]"))
	ts.Tick(400)
	age, _ := w.Block(0, 64, 0).Property("age")
	if age != "0" {
		t.Fatalf("crop grew while disabled: %v", w.Block(0, 64, 0))
	}
}

func TestLeverPowersWireAndLamp(t *testing.T) {
	ts, _ := newTest(t, DefaultOptions())
	w := ts.World()
	lever := block(t, w, "lever[face=floor,facing=north,powered=false]")
	wire := block(t, w, "redstone_wire[power=0]")
	lamp := block(t, w, "redstone_lamp[lit=false]")
	w.SetBlock(0, 64, 0, lever)
	w.SetBlock(1, 64, 0, wire)
	w.SetBlock(2, 64, 0, lamp)
	ts.Tick(5)
	if got := wirePower(w.Block(1, 64, 0)); got != 0 {
		t.Fatalf("wire powered before the lever: %d", got)
	}
	p := ts.Join("A")
	ts.InteractBlock(p, 0, 64, 0, 1)
	ts.Tick(5)
	if got := wirePower(w.Block(1, 64, 0)); got != 15 {
		t.Fatalf("wire power = %d, want 15", got)
	}
	if !litProp(w.Block(2, 64, 0)) {
		t.Fatal("lamp is off")
	}
	if _, ok := w.Block(1, 64, 0).Property("east"); !ok {
		t.Fatal("wire lost its connection properties")
	}
	ts.InteractBlock(p, 0, 64, 0, 1)
	ts.Tick(5)
	if got := wirePower(w.Block(1, 64, 0)); got != 0 {
		t.Fatalf("wire power after toggle = %d, want 0", got)
	}
	if litProp(w.Block(2, 64, 0)) {
		t.Fatal("lamp is still on")
	}
}

func TestWirePowerDecays(t *testing.T) {
	ts, _ := newTest(t, DefaultOptions())
	w := ts.World()
	w.SetBlock(0, 64, 0, block(t, w, "redstone_block"))
	for x := 1; x <= 5; x++ {
		w.SetBlock(x, 64, 0, block(t, w, "redstone_wire[power=0]"))
	}
	ts.Tick(5)
	if got := wirePower(w.Block(1, 64, 0)); got != 15 {
		t.Fatalf("power at 1 = %d", got)
	}
	if got := wirePower(w.Block(2, 64, 0)); got != 14 {
		t.Fatalf("power at 2 = %d", got)
	}
	if got := wirePower(w.Block(5, 64, 0)); got != 11 {
		t.Fatalf("power at 5 = %d", got)
	}
}

func TestTorchTurnsOffWhenSupportIsPowered(t *testing.T) {
	ts, _ := newTest(t, DefaultOptions())
	w := ts.World()
	w.SetBlock(0, 64, 0, block(t, w, "stone"))
	torch := block(t, w, "redstone_torch[lit=true]")
	w.SetBlock(0, 65, 0, torch)
	w.SetBlock(1, 65, 0, block(t, w, "redstone_wire[power=0]"))
	w.SetBlock(2, 65, 0, block(t, w, "redstone_lamp[lit=false]"))
	w.SetBlock(0, 64, 1, block(t, w, "lever[face=floor,facing=north,powered=false]"))
	ts.Tick(10)
	if !litProp(w.Block(0, 65, 0)) {
		t.Fatal("torch off without power")
	}
	if got := wirePower(w.Block(1, 65, 0)); got != 15 {
		t.Fatalf("wire powered by torch = %d", got)
	}
	if !litProp(w.Block(2, 65, 0)) {
		t.Fatal("lamp off with lit torch")
	}

	p := ts.Join("A")
	ts.InteractBlock(p, 0, 64, 1, 1) // power the support block
	ts.Tick(10)
	if litProp(w.Block(0, 65, 0)) {
		t.Fatal("torch still lit on powered support")
	}
	if got := wirePower(w.Block(1, 65, 0)); got != 0 {
		t.Fatalf("wire still powered: %d", got)
	}
	if litProp(w.Block(2, 65, 0)) {
		t.Fatal("lamp still lit")
	}

	ts.InteractBlock(p, 0, 64, 1, 1)
	ts.Tick(10)
	if !litProp(w.Block(0, 65, 0)) {
		t.Fatal("torch did not relight")
	}
	if !litProp(w.Block(2, 65, 0)) {
		t.Fatal("lamp did not relight")
	}
}

func TestTorchBreaksWithoutSupport(t *testing.T) {
	ts, _ := newTest(t, DefaultOptions())
	w := ts.World()
	w.SetBlock(0, 64, 0, block(t, w, "stone"))
	w.SetBlock(0, 65, 0, block(t, w, "redstone_torch[lit=true]"))
	w.SetBlock(0, 64, 0, server.Air)
	ts.Tick(5)
	if got := w.Block(0, 65, 0); got != server.Air {
		t.Fatalf("torch floating: %v", got)
	}
}

func TestButtonReleases(t *testing.T) {
	ts, _ := newTest(t, DefaultOptions())
	w := ts.World()
	button := block(t, w, "stone_button[face=floor,facing=north,powered=false]")
	w.SetBlock(0, 64, 0, button)
	p := ts.Join("A")
	ts.InteractBlock(p, 0, 64, 0, 1)
	ts.Tick(1)
	if !poweredProp(w.Block(0, 64, 0)) {
		t.Fatal("button not pressed")
	}
	ts.Tick(18)
	if !poweredProp(w.Block(0, 64, 0)) {
		t.Fatal("button released too early")
	}
	ts.Tick(1)
	if poweredProp(w.Block(0, 64, 0)) {
		t.Fatal("button stayed pressed")
	}
}

func TestBreakAndPlace(t *testing.T) {
	ts, _ := newTest(t, DefaultOptions())
	w := ts.World()
	p := ts.Join("A")
	w.SetBlock(0, 64, 0, block(t, w, "stone"))
	ts.Dig(p, 0, 64, 0, server.DigFinished)
	if got := w.Block(0, 64, 0); got != server.Air {
		t.Fatalf("block not broken: %v", got)
	}
	p.Inventory().SetItem(0, server.ItemStack{Type: server.MustItem("stone"), Count: 64})
	if !ts.Place(p, 0, 64, 0) {
		t.Fatal("place was refused")
	}
	if got := w.Block(0, 64, 0); got.Name() != "stone" {
		t.Fatalf("placed block = %v", got)
	}
}

func TestOptionsTurnFeaturesOff(t *testing.T) {
	opt := DefaultOptions()
	opt.Water = false
	ts, _ := newTest(t, opt)
	w := ts.World()
	w.Fill(-8, 63, -8, 8, 63, 8, block(t, w, "stone"))
	w.SetBlock(0, 64, 0, block(t, w, "water[level=0]"))
	ts.Tick(50)
	if got := w.Block(1, 64, 0); got != server.Air {
		t.Fatalf("water flowed while disabled: %v", got)
	}
}

func TestReschedulesAfterWorldRestore(t *testing.T) {
	dir := t.TempDir()
	ts, err := server.NewTestServer(server.Config{ViewDistance: 4}, New(DefaultOptions()), worldsave.New(dir, 0))
	if err != nil {
		t.Fatal(err)
	}
	w := ts.World()
	w.Fill(-8, 63, -8, 8, 63, 8, block(t, w, "stone"))
	w.SetBlock(0, 64, 0, block(t, w, "water[level=0]"))
	ts.Console("save-all")

	ts2, err := server.NewTestServer(server.Config{ViewDistance: 4}, New(DefaultOptions()), worldsave.New(dir, 0))
	if err != nil {
		t.Fatal(err)
	}
	ts2.Tick(5)
	if got := ts2.World().Block(1, 64, 0); got != block(t, w, "water[level=1]") {
		t.Fatalf("saved water did not flow after restore: %v", got)
	}
}

func TestRegisteredModule(t *testing.T) {
	m, err := server.NewModule("blockupdate", map[string]any{"water": false})
	if err != nil {
		t.Fatal(err)
	}
	if m.Name() != "blockupdate" {
		t.Fatalf("module = %v", m)
	}
	if _, err := server.NewModule("blockupdate", map[string]any{"water": "yes"}); err == nil {
		t.Fatal("wrong type accepted")
	}
}
