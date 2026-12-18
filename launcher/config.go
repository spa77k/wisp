package launcher

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spa77k/wisp/server"
)

const defaultConfigFile = "wisp.json"

// FileConfig is the wisp.json configuration file. Missing fields fall back to environment
// variables and then to the built-in defaults.
type FileConfig struct {
	Port                     *int                       `json:"port,omitempty"`
	MOTD                     *string                    `json:"motd,omitempty"`
	MaxPlayers               *int                       `json:"maxPlayers,omitempty"`
	MaxConnections           *int                       `json:"maxConnections,omitempty"`
	LoginThrottleMs          *int                       `json:"loginThrottleMs,omitempty"`
	OnlineMode               *bool                      `json:"onlineMode,omitempty"`
	SessionServer            *string                    `json:"sessionServer,omitempty"`
	VelocityForwardingSecret *string                    `json:"velocityForwardingSecret,omitempty"`
	ViewDistance             *int                       `json:"viewDistance,omitempty"`
	Whitelist                *[]string                  `json:"whitelist,omitempty"`
	Ops                      *[]string                  `json:"ops,omitempty"`
	RCONPort                 *int                       `json:"rconPort,omitempty"`
	RCONPassword             *string                    `json:"rconPassword,omitempty"`
	LogDir                   *string                    `json:"logDir,omitempty"`
	Modules                  *map[string]map[string]any `json:"modules,omitempty"`
	ExternalModules          []string                   `json:"externalModules,omitempty"`
}

type moduleSetting struct {
	name     string
	settings map[string]any
}

type runtimeSettings struct {
	server  server.Config
	logDir  string
	modules []moduleSetting
}

func loadFileConfig(path string) (*FileConfig, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &FileConfig{}, nil
	}
	if err != nil {
		return nil, err
	}
	fc := &FileConfig{}
	if len(bytes.TrimSpace(data)) == 0 {
		return fc, nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(fc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return fc, nil
}

func saveFileConfig(path string, fc *FileConfig) error {
	data, err := json.MarshalIndent(fc, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	// Write a temporary file in the same directory and rename it over path, so that a
	// failed write never leaves wisp.json truncated.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".wisp.json.*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return nil
}

func buildRuntime(fc *FileConfig) (runtimeSettings, error) {
	port := 25565
	if fc.Port != nil {
		port = *fc.Port
	}
	if v, ok := envInt("SERVER_PORT"); ok {
		port = v
	}
	motd := "A Minecraft Server"
	if fc.MOTD != nil {
		motd = *fc.MOTD
	}
	if v, ok := envStr("MOTD"); ok {
		motd = v
	}
	maxPlayers := 20
	if fc.MaxPlayers != nil {
		maxPlayers = *fc.MaxPlayers
	}
	if v, ok := envInt("MAX_PLAYERS"); ok {
		maxPlayers = v
	}
	maxConnections := 0
	if fc.MaxConnections != nil {
		maxConnections = *fc.MaxConnections
	}
	if v, ok := envInt("MAX_CONNECTIONS"); ok {
		maxConnections = v
	}
	loginThrottleMs := 1000
	if fc.LoginThrottleMs != nil {
		loginThrottleMs = *fc.LoginThrottleMs
	}
	if v, ok := envInt("LOGIN_THROTTLE_MS"); ok {
		loginThrottleMs = v
	}
	onlineMode := true
	if fc.OnlineMode != nil {
		onlineMode = *fc.OnlineMode
	}
	if raw, ok := os.LookupEnv("ONLINE_MODE"); ok && raw != "" {
		onlineMode = !strings.EqualFold(raw, "false")
	}
	sessionServer := ""
	if fc.SessionServer != nil {
		sessionServer = *fc.SessionServer
	}
	if v, ok := envStr("SESSION_SERVER"); ok {
		sessionServer = v
	}
	velocitySecret := ""
	if fc.VelocityForwardingSecret != nil {
		velocitySecret = *fc.VelocityForwardingSecret
	}
	if v, ok := envStr("VELOCITY_FORWARDING_SECRET"); ok {
		velocitySecret = v
	}
	viewDistance := 8
	if fc.ViewDistance != nil {
		viewDistance = *fc.ViewDistance
	}
	if v, ok := envInt("VIEW_DISTANCE"); ok {
		viewDistance = v
	}
	var whitelist []string
	if fc.Whitelist != nil {
		whitelist = append([]string(nil), (*fc.Whitelist)...)
	}
	if v, ok := envStr("WHITELIST"); ok {
		whitelist = list(v)
	}
	var ops []string
	if fc.Ops != nil {
		ops = append([]string(nil), (*fc.Ops)...)
	}
	if v, ok := envStr("OPS"); ok {
		ops = list(v)
	}
	rconPort := 25575
	if fc.RCONPort != nil {
		rconPort = *fc.RCONPort
	}
	if v, ok := envInt("RCON_PORT"); ok {
		rconPort = v
	}
	rconPassword := ""
	if fc.RCONPassword != nil {
		rconPassword = *fc.RCONPassword
	}
	if v, ok := envStr("RCON_PASSWORD"); ok {
		rconPassword = v
	}
	logDir := "logs"
	if fc.LogDir != nil {
		logDir = *fc.LogDir
	}
	if v, ok := envStr("LOG_DIR"); ok {
		logDir = v
	}

	mods, err := moduleSettings(fc)
	if err != nil {
		return runtimeSettings{}, err
	}
	cfg := server.Config{
		Addr:           "0.0.0.0:" + strconv.Itoa(port),
		MOTD:           motd,
		MaxPlayers:     maxPlayers,
		MaxConnections: maxConnections,
		LoginThrottle:  time.Duration(loginThrottleMs) * time.Millisecond,
		OnlineMode:     onlineMode,
		SessionServer:  sessionServer,
		VelocitySecret: velocitySecret,
		ViewDistance:   viewDistance,
		Whitelist:      whitelist,
		WhitelistOn:    len(whitelist) > 0,
		Ops:            ops,
		RCONAddr:       "0.0.0.0:" + strconv.Itoa(rconPort),
		RCONPassword:   rconPassword,
	}
	return runtimeSettings{server: cfg, logDir: logDir, modules: mods}, nil
}

func moduleSettings(fc *FileConfig) ([]moduleSetting, error) {
	var names []string
	var table map[string]map[string]any
	if raw := os.Getenv("MODULES"); strings.TrimSpace(raw) != "" {
		names = list(raw)
		if fc.Modules != nil {
			table = *fc.Modules
		}
	} else if fc.Modules != nil {
		table = *fc.Modules
		for n := range table {
			names = append(names, n)
		}
		sort.Strings(names)
	} else {
		names = server.DefaultModules()
	}
	seen := map[string]bool{}
	out := make([]moduleSetting, 0, len(names))
	for _, n := range names {
		if seen[n] {
			continue
		}
		seen[n] = true
		var s map[string]any
		if table != nil {
			if raw, ok := table[n]; ok {
				s = raw
			}
		}
		out = append(out, moduleSetting{name: n, settings: s})
	}
	return out, nil
}

// effectiveModuleTable returns the enabled modules as a table that CLI edits can change.
// When wisp.json has no "modules" key, the default modules are included so that enabling
// another module keeps them. MODULES is ignored here: it only overrides the modules at
// startup, and following it would drop the modules wisp.json lists from the saved file.
func effectiveModuleTable(fc *FileConfig) map[string]map[string]any {
	out := map[string]map[string]any{}
	if fc.Modules != nil {
		for n, s := range *fc.Modules {
			if s == nil {
				out[n] = map[string]any{}
			} else {
				out[n] = copyMap(s)
			}
		}
		return out
	}
	for _, n := range server.DefaultModules() {
		out[n] = map[string]any{}
	}
	return out
}

func setModuleTable(fc *FileConfig, table map[string]map[string]any) {
	m := table
	fc.Modules = &m
}

func copyMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func envStr(key string) (string, bool) {
	v := os.Getenv(key)
	if v == "" {
		return "", false
	}
	return v, true
}

func envInt(key string) (int, bool) {
	v := os.Getenv(key)
	if v == "" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

func list(s string) []string {
	var out []string
	for _, e := range strings.Split(s, ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}
