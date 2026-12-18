package server

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"sync"
)

// Modules can register themselves by name, usually from an init function, so that a program
// only has to import their packages:
//
//	func init() { server.RegisterModule("mymod", func() server.Module { return New() }) }
//
// The launcher package then picks the registered modules named in the MODULES setting or in
// wisp.json.

// SettingInfo describes a setting a module accepts.
type SettingInfo struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Default     any    `json:"default,omitempty"`
}

// ModuleInfo describes a module for wisp.json and the wisp module commands.
type ModuleInfo struct {
	Name           string        `json:"name"`
	Version        string        `json:"version,omitempty"`
	Description    string        `json:"description,omitempty"`
	DefaultEnabled bool          `json:"defaultEnabled,omitempty"`
	Settings       []SettingInfo `json:"settings,omitempty"`
}

// Settings are the settings a module receives from wisp.json.
type Settings map[string]any

// Bool returns the boolean setting, or def when it is not set.
func (s Settings) Bool(name string, def bool) bool {
	if v, ok := s[name].(bool); ok {
		return v
	}
	return def
}

// Int returns the integer setting, or def when it is not set.
func (s Settings) Int(name string, def int) int {
	switch v := s[name].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return int(i)
		}
	}
	return def
}

// String returns the string setting, or def when it is not set.
func (s Settings) String(name string, def string) string {
	if v, ok := s[name].(string); ok {
		return v
	}
	return def
}

type registeredModule struct {
	info    ModuleInfo
	factory func(Settings) (Module, error)
}

var (
	regMu   sync.Mutex
	regMods = map[string]registeredModule{}
)

// RegisterModule makes a module available under a name. It panics if the name is taken.
// The module is enabled by default when neither wisp.json nor MODULES selects modules.
func RegisterModule(name string, factory func() Module) {
	RegisterModuleInfo(ModuleInfo{Name: name, DefaultEnabled: true}, func(Settings) (Module, error) {
		return factory(), nil
	})
}

// RegisterModuleInfo makes a module available with metadata and settings. It panics if the
// name is empty or taken.
func RegisterModuleInfo(info ModuleInfo, factory func(Settings) (Module, error)) {
	if info.Name == "" {
		panic("module name is empty")
	}
	if factory == nil {
		panic(fmt.Sprintf("module %q has no factory", info.Name))
	}
	regMu.Lock()
	defer regMu.Unlock()
	if _, dup := regMods[info.Name]; dup {
		panic(fmt.Sprintf("module %q registered twice", info.Name))
	}
	regMods[info.Name] = registeredModule{info: info, factory: factory}
}

// RegisteredModule returns a new instance of a registered module with its default settings.
func RegisteredModule(name string) (Module, bool) {
	regMu.Lock()
	r, ok := regMods[name]
	regMu.Unlock()
	if !ok {
		return nil, false
	}
	m, err := r.factory(defaultSettings(r.info, nil))
	if err != nil || m == nil {
		return nil, false
	}
	return m, true
}

// NewModule returns a new instance of a registered module with the given settings, as read
// from wisp.json. Unknown settings and settings of the wrong type are errors.
func NewModule(name string, raw map[string]any) (Module, error) {
	regMu.Lock()
	r, ok := regMods[name]
	regMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown module %q", name)
	}
	settings, err := parseSettings(r.info, raw)
	if err != nil {
		return nil, err
	}
	m, err := r.factory(settings)
	if err != nil {
		return nil, fmt.Errorf("module %q: %w", name, err)
	}
	if m == nil {
		return nil, fmt.Errorf("module %q returned no instance", name)
	}
	return m, nil
}

func defaultSettings(info ModuleInfo, raw map[string]any) Settings {
	out := Settings{}
	for _, s := range info.Settings {
		if s.Default != nil {
			out[s.Name] = s.Default
		}
	}
	for k, v := range raw {
		out[k] = v
	}
	return out
}

func parseSettings(info ModuleInfo, raw map[string]any) (Settings, error) {
	decl := map[string]SettingInfo{}
	for _, s := range info.Settings {
		decl[s.Name] = s
	}
	out := Settings{}
	for _, s := range info.Settings {
		if s.Default != nil {
			out[s.Name] = s.Default
		}
	}
	for k, v := range raw {
		si, ok := decl[k]
		if !ok {
			return nil, fmt.Errorf("module %q: unknown setting %q", info.Name, k)
		}
		val, err := coerceSetting(v, si.Default)
		if err != nil {
			return nil, fmt.Errorf("module %q: setting %q: %w", info.Name, k, err)
		}
		out[k] = val
	}
	return out, nil
}

func coerceSetting(v, def any) (any, error) {
	switch def.(type) {
	case bool:
		b, ok := v.(bool)
		if !ok {
			return nil, fmt.Errorf("must be true or false")
		}
		return b, nil
	case int:
		switch n := v.(type) {
		case int:
			return n, nil
		case int64:
			return int(n), nil
		case float64:
			if math.Trunc(n) != n {
				return nil, fmt.Errorf("must be an integer")
			}
			return int(n), nil
		case json.Number:
			i, err := n.Int64()
			if err != nil {
				return nil, fmt.Errorf("must be an integer")
			}
			return int(i), nil
		}
		return nil, fmt.Errorf("must be an integer")
	case string:
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("must be a string")
		}
		return s, nil
	default:
		return v, nil
	}
}

// RegisteredModules returns the registered names, sorted.
func RegisteredModules() []string {
	regMu.Lock()
	defer regMu.Unlock()
	out := make([]string, 0, len(regMods))
	for n := range regMods {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// ModuleInfos returns the metadata of every registered module, sorted by name.
func ModuleInfos() []ModuleInfo {
	regMu.Lock()
	defer regMu.Unlock()
	out := make([]ModuleInfo, 0, len(regMods))
	for _, r := range regMods {
		out = append(out, r.info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ModuleInfoOf returns the metadata of a registered module.
func ModuleInfoOf(name string) (ModuleInfo, bool) {
	regMu.Lock()
	r, ok := regMods[name]
	regMu.Unlock()
	return r.info, ok
}

// DefaultModules returns the names of the modules enabled by default, sorted.
func DefaultModules() []string {
	regMu.Lock()
	defer regMu.Unlock()
	var out []string
	for n, r := range regMods {
		if r.info.DefaultEnabled {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}
