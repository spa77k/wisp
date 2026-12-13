package server

import (
	"fmt"
	"sort"
	"sync"
)

// Modules can register themselves by name, usually from an init function, so that a program
// only has to import their packages:
//
//	func init() { server.RegisterModule("spleef", func() server.Module { return New() }) }
//
// The launcher package then picks the registered modules named in the MODULES setting.

var (
	regMu   sync.Mutex
	regMods = map[string]func() Module{}
)

// RegisterModule makes a module available under a name. It panics if the name is taken.
func RegisterModule(name string, factory func() Module) {
	regMu.Lock()
	defer regMu.Unlock()
	if _, dup := regMods[name]; dup {
		panic(fmt.Sprintf("module %q registered twice", name))
	}
	regMods[name] = factory
}

// RegisteredModule returns a new instance of a registered module.
func RegisteredModule(name string) (Module, bool) {
	regMu.Lock()
	f, ok := regMods[name]
	regMu.Unlock()
	if !ok {
		return nil, false
	}
	return f(), true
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
