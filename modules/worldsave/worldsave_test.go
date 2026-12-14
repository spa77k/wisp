package worldsave

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spa77k/wisp/server"
)

func TestSaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	mod := New(dir, 0)
	ts, err := server.NewTestServer(server.Config{ViewDistance: 4}, mod)
	if err != nil {
		t.Fatal(err)
	}
	w := ts.World()
	w.SetBlock(0, 64, 0, server.MustBlock("stone"))
	w.SetBlock(10, -20, 30, server.MustBlock("redstone_lamp[lit=true]"))
	w.SetSign(0, 65, 0, server.Sign{
		Front:   [4]server.Component{server.Text("spawn"), server.Text("here"), server.Text(""), server.Text("")},
		Glowing: true,
	})
	w.SetSpawn(server.Location{X: 1.5, Y: 70, Z: 2.5, Yaw: 90, Pitch: 5})
	w.SetTime(9000, false)
	if lines := ts.Console("save-all"); len(lines) != 2 {
		t.Fatalf("save-all replies = %v", lines)
	}

	// A fresh server loading the same directory gets the saved world back.
	ts2, err := server.NewTestServer(server.Config{ViewDistance: 4}, New(dir, 0))
	if err != nil {
		t.Fatal(err)
	}
	w2 := ts2.World()
	if got := w2.Block(0, 64, 0); got != server.MustBlock("stone") {
		t.Fatalf("stone = %v", got)
	}
	if got := w2.Block(10, -20, 30); got != server.MustBlock("redstone_lamp[lit=true]") {
		t.Fatalf("lamp = %v", got)
	}
	sg := w2.SignAt(0, 65, 0)
	if sg == nil || sg.Front[0].PlainText() != "spawn" || sg.Front[1].PlainText() != "here" || !sg.Glowing {
		t.Fatalf("sign = %+v", sg)
	}
	if sp := w2.Spawn(); sp.X != 1.5 || sp.Y != 70 || sp.Z != 2.5 || sp.Yaw != 90 || sp.Pitch != 5 {
		t.Fatalf("spawn = %+v", sp)
	}
	if tod, adv := w2.Time(); tod != 9000 || adv {
		t.Fatalf("time = %d %v", tod, adv)
	}
}

func TestAutoSaveAndSaveOff(t *testing.T) {
	dir := t.TempDir()
	mod := New(dir, 10)
	ts, err := server.NewTestServer(server.Config{ViewDistance: 4}, mod)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mod.Path()); !os.IsNotExist(err) {
		t.Fatalf("file exists before first save: %v", err)
	}
	ts.World().SetBlock(0, 64, 0, server.MustBlock("stone"))
	ts.Tick(9)
	if _, err := os.Stat(mod.Path()); !os.IsNotExist(err) {
		t.Fatalf("saved before the interval: %v", err)
	}
	ts.Tick(1)
	if _, err := os.Stat(mod.Path()); err != nil {
		t.Fatalf("not saved at the interval: %v", err)
	}

	ts.Console("save-off")
	ts.World().SetBlock(0, 64, 0, server.MustBlock("snow_block"))
	ts.Tick(20)
	ts2, err := server.NewTestServer(server.Config{ViewDistance: 4}, New(dir, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got := ts2.World().Block(0, 64, 0); got != server.MustBlock("stone") {
		t.Fatalf("save-off still saved: %v", got)
	}

	ts.Console("save-on")
	ts.Tick(10)
	ts3, err := server.NewTestServer(server.Config{ViewDistance: 4}, New(dir, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got := ts3.World().Block(0, 64, 0); got != server.MustBlock("snow_block") {
		t.Fatalf("save-on did not save: %v", got)
	}
}

func TestStopSavesEvenWhenSaveOff(t *testing.T) {
	dir := t.TempDir()
	mod := New(dir, 0)
	ts, err := server.NewTestServer(server.Config{ViewDistance: 4}, mod)
	if err != nil {
		t.Fatal(err)
	}
	ts.World().SetBlock(0, 64, 0, server.MustBlock("stone"))
	ts.Console("save-off")
	mod.OnStop()
	ts2, err := server.NewTestServer(server.Config{ViewDistance: 4}, New(dir, 0))
	if err != nil {
		t.Fatal(err)
	}
	if got := ts2.World().Block(0, 64, 0); got != server.MustBlock("stone") {
		t.Fatalf("stop did not save: %v", got)
	}
}

func TestBrokenFileFailsInit(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte("not gzip"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := server.NewTestServer(server.Config{ViewDistance: 4}, New(dir, 0))
	if err == nil || !strings.Contains(err.Error(), "worldsave") {
		t.Fatalf("broken file error = %v", err)
	}
}

func TestRegisteredWithSettings(t *testing.T) {
	m, err := server.NewModule("worldsave", map[string]any{"dir": t.TempDir(), "interval": float64(0)})
	if err != nil {
		t.Fatal(err)
	}
	if m.Name() != "worldsave" {
		t.Fatalf("module = %v", m)
	}
	if _, err := server.NewModule("worldsave", map[string]any{"nope": true}); err == nil {
		t.Fatal("unknown setting accepted")
	}
	if _, err := server.NewModule("worldsave", map[string]any{"interval": "fast"}); err == nil {
		t.Fatal("wrong setting type accepted")
	}
}
