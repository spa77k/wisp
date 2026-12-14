// Package worldsave is a module that saves the world (blocks, signs, spawn point and time of
// day) to disk and loads it again at startup.
package worldsave

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spa77k/wisp/server"
)

const fileName = "world.json.gz"

func init() {
	server.RegisterModuleInfo(server.ModuleInfo{
		Name:        "worldsave",
		Version:     "1.0.0",
		Description: "Saves blocks, signs, spawn and time to a file and loads them at startup",
		Settings: []server.SettingInfo{
			{Name: "dir", Default: "world", Description: "Directory to keep the world file in"},
			{Name: "interval", Default: 6000, Description: "Ticks between automatic saves (0 turns it off)"},
		},
	}, func(st server.Settings) (server.Module, error) {
		return New(st.String("dir", "world"), st.Int("interval", 6000)), nil
	})
}

// Module is the worldsave module.
type Module struct {
	s        *server.Server
	dir      string
	interval int
}

// New returns a worldsave module that keeps its file in dir and saves every interval ticks.
func New(dir string, interval int) *Module {
	if dir == "" {
		dir = "world"
	}
	if interval < 0 {
		interval = 0
	}
	return &Module{dir: dir, interval: interval}
}

// Name returns the module name.
func (m *Module) Name() string { return "worldsave" }

// Dir returns the directory the world file is stored in.
func (m *Module) Dir() string { return m.dir }

// Path returns the path of the world file.
func (m *Module) Path() string { return filepath.Join(m.dir, fileName) }

// Init loads the saved world if there is one.
func (m *Module) Init(s *server.Server) error {
	m.s = s
	snap, err := m.load()
	if errors.Is(err, os.ErrNotExist) {
		s.Log().Infof("worldsave: starting a fresh world (will save to %s)", m.Path())
		return nil
	}
	if err != nil {
		return fmt.Errorf("worldsave: %w", err)
	}
	s.World().Restore(snap)
	s.Log().Infof("worldsave: loaded %d blocks from %s", len(snap.Blocks), m.Path())
	return nil
}

// OnTick saves automatically at the configured interval while /save-on is in effect.
func (m *Module) OnTick(tick int64) {
	if m.interval <= 0 || !m.s.AutoSave() || tick%int64(m.interval) != 0 {
		return
	}
	if err := m.Save(); err != nil {
		m.s.Log().Warnf("worldsave: %v", err)
	}
}

// OnSave runs for /save-all.
func (m *Module) OnSave(flush bool) error {
	return m.save(flush)
}

// OnStop saves the world before the server shuts down.
func (m *Module) OnStop() {
	if err := m.save(false); err != nil {
		m.s.Log().Warnf("worldsave: %v", err)
		return
	}
	m.s.Log().Infof("worldsave: saved world to %s", m.Path())
}

// Save writes the world now.
func (m *Module) Save() error {
	return m.save(false)
}

func (m *Module) save(flush bool) error {
	snap := m.s.World().Snapshot()
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", m.dir, err)
	}
	tmp, err := os.CreateTemp(m.dir, fileName+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	zw := gzip.NewWriter(tmp)
	if err := json.NewEncoder(zw).Encode(snap); err != nil {
		zw.Close()
		tmp.Close()
		return fmt.Errorf("write world: %w", err)
	}
	if err := zw.Close(); err != nil {
		tmp.Close()
		return fmt.Errorf("write world: %w", err)
	}
	if flush {
		if err := tmp.Sync(); err != nil {
			tmp.Close()
			return fmt.Errorf("sync world: %w", err)
		}
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close world: %w", err)
	}
	if err := os.Rename(tmpName, m.Path()); err != nil {
		return fmt.Errorf("replace %s: %w", m.Path(), err)
	}
	return nil
}

func (m *Module) load() (server.WorldSnapshot, error) {
	var snap server.WorldSnapshot
	f, err := os.Open(m.Path())
	if err != nil {
		return snap, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return snap, fmt.Errorf("read %s: %w", m.Path(), err)
	}
	defer zr.Close()
	if err := json.NewDecoder(zr).Decode(&snap); err != nil {
		return snap, fmt.Errorf("read %s: %w", m.Path(), err)
	}
	return snap, nil
}
