package launcher

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/spa77k/wisp/server"
)

type fakeMod struct{ st server.Settings }

func (*fakeMod) Name() string { return "testmod" }

func init() {
	server.RegisterModuleInfo(server.ModuleInfo{
		Name:        "testmod",
		Version:     "1.2.3",
		Description: "a test module",
		Settings: []server.SettingInfo{
			{Name: "greeting", Default: "hi", Description: "what to say"},
		},
	}, func(st server.Settings) (server.Module, error) {
		return &fakeMod{st: st}, nil
	})
	server.RegisterModule("testdefault", func() server.Module { return &fakeMod{} })
}

func clearEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"WISP_CONFIG", "SERVER_PORT", "MOTD", "MAX_PLAYERS", "MAX_CONNECTIONS",
		"LOGIN_THROTTLE_MS", "ONLINE_MODE", "SESSION_SERVER", "VELOCITY_FORWARDING_SECRET",
		"VIEW_DISTANCE", "WHITELIST", "OPS", "RCON_PORT", "RCON_PASSWORD", "LOG_DIR", "MODULES",
	} {
		t.Setenv(k, "")
	}
}

func moduleNames(ms []moduleSetting) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.name
	}
	sort.Strings(out)
	return out
}

func TestBuildRuntimeFromFileAndEnv(t *testing.T) {
	clearEnv(t)
	port, motd, online := 25570, "hello", false
	wl := []string{"alice"}
	table := map[string]map[string]any{"testmod": {"greeting": "yo"}}
	fc := &FileConfig{Port: &port, MOTD: &motd, OnlineMode: &online, Whitelist: &wl, Modules: &table}
	rt, err := buildRuntime(fc)
	if err != nil {
		t.Fatal(err)
	}
	if rt.server.Addr != "0.0.0.0:25570" || rt.server.MOTD != "hello" || rt.server.OnlineMode {
		t.Fatalf("server config = %+v", rt.server)
	}
	if len(rt.server.Whitelist) != 1 || rt.server.Whitelist[0] != "alice" || !rt.server.WhitelistOn {
		t.Fatalf("whitelist = %v", rt.server.Whitelist)
	}
	if len(rt.modules) != 1 || rt.modules[0].name != "testmod" || rt.modules[0].settings["greeting"] != "yo" {
		t.Fatalf("modules = %+v", rt.modules)
	}

	t.Setenv("SERVER_PORT", "25580")
	t.Setenv("MODULES", "testmod")
	t.Setenv("ONLINE_MODE", "true")
	t.Setenv("WHITELIST", "bob,carol")
	rt, err = buildRuntime(fc)
	if err != nil {
		t.Fatal(err)
	}
	if rt.server.Addr != "0.0.0.0:25580" || !rt.server.OnlineMode {
		t.Fatalf("env did not override: %+v", rt.server)
	}
	if strings.Join(rt.server.Whitelist, ",") != "bob,carol" {
		t.Fatalf("whitelist env override = %v", rt.server.Whitelist)
	}
	if len(rt.modules) != 1 || rt.modules[0].name != "testmod" || rt.modules[0].settings["greeting"] != "yo" {
		t.Fatalf("modules with env = %+v", rt.modules)
	}
}

func TestDefaultModulesAndEmptyModules(t *testing.T) {
	clearEnv(t)
	rt, err := buildRuntime(&FileConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if names := moduleNames(rt.modules); len(names) != 1 || names[0] != "testdefault" {
		t.Fatalf("default modules = %v", names)
	}
	empty := map[string]map[string]any{}
	rt, err = buildRuntime(&FileConfig{Modules: &empty})
	if err != nil {
		t.Fatal(err)
	}
	if len(rt.modules) != 0 {
		t.Fatalf("empty modules map loaded %+v", rt.modules)
	}
}

func TestLoadSaveConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wisp.json")
	port := 25600
	empty := map[string]map[string]any{}
	fc := &FileConfig{Port: &port, Modules: &empty}
	if err := saveFileConfig(path, fc); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"modules": {}`) {
		t.Fatalf("empty modules map not written as {}:\n%s", data)
	}
	loaded, err := loadFileConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Port == nil || *loaded.Port != 25600 || loaded.Modules == nil || len(*loaded.Modules) != 0 {
		t.Fatalf("loaded = %+v", loaded)
	}
	missing, err := loadFileConfig(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil || missing.Modules != nil {
		t.Fatalf("missing file = %+v, %v", missing, err)
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte(`{"bogus": 1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadFileConfig(bad); err == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestModuleEnableDisable(t *testing.T) {
	clearEnv(t)
	path := filepath.Join(t.TempDir(), "wisp.json")
	var buf bytes.Buffer
	if err := runModuleCommand(path, []string{"enable", "testmod"}, &buf); err != nil {
		t.Fatal(err)
	}
	fc, err := loadFileConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for n := range *fc.Modules {
		names[n] = true
	}
	if !names["testmod"] || !names["testdefault"] {
		t.Fatalf("modules after enable = %v", names)
	}
	if err := runModuleCommand(path, []string{"disable", "testmod"}, &buf); err != nil {
		t.Fatal(err)
	}
	fc, _ = loadFileConfig(path)
	if _, ok := (*fc.Modules)["testmod"]; ok {
		t.Fatal("testmod still enabled")
	}
	if _, ok := (*fc.Modules)["testdefault"]; !ok {
		t.Fatal("disabling testmod dropped the default module")
	}
	if err := runModuleCommand(path, []string{"disable", "testdefault"}, &buf); err != nil {
		t.Fatal(err)
	}
	fc, _ = loadFileConfig(path)
	if fc.Modules == nil || len(*fc.Modules) != 0 {
		t.Fatalf("modules after disabling all = %+v", fc.Modules)
	}
	if err := runModuleCommand(path, []string{"enable", "nope"}, &buf); err == nil {
		t.Fatal("enabled an unknown module")
	}
}

// MODULES only overrides the modules at startup: CLI edits must keep what wisp.json lists.
func TestModuleCommandsIgnoreModulesEnv(t *testing.T) {
	clearEnv(t)
	path := filepath.Join(t.TempDir(), "wisp.json")
	if err := os.WriteFile(path, []byte(`{"modules": {"testdefault": {}, "testmod": {"greeting": "yo"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MODULES", "testdefault")
	var buf bytes.Buffer
	if err := runModuleCommand(path, []string{"enable", "testdefault"}, &buf); err != nil {
		t.Fatal(err)
	}
	if err := runModuleCommand(path, []string{"disable", "testdefault"}, &buf); err != nil {
		t.Fatal(err)
	}
	fc, err := loadFileConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := (*fc.Modules)["testmod"]; !ok || s["greeting"] != "yo" {
		t.Fatalf("disable with MODULES dropped testmod: %+v", fc.Modules)
	}
	if err := runModuleCommand(path, []string{"enable", "testdefault"}, &buf); err != nil {
		t.Fatal(err)
	}
	if err := runModuleCommand(path, []string{"remove", "testdefault"}, &buf); err != nil {
		t.Fatal(err)
	}
	fc, _ = loadFileConfig(path)
	if s, ok := (*fc.Modules)["testmod"]; !ok || s["greeting"] != "yo" || len(*fc.Modules) != 1 {
		t.Fatalf("remove with MODULES changed other modules: %+v", fc.Modules)
	}
	// Startup still follows MODULES.
	rt, err := buildRuntime(fc)
	if err != nil {
		t.Fatal(err)
	}
	if names := moduleNames(rt.modules); len(names) != 1 || names[0] != "testdefault" {
		t.Fatalf("startup modules with MODULES = %v", names)
	}
}

func TestSaveFileConfigLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wisp.json")
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	port := 25570
	if err := saveFileConfig(path, &FileConfig{Port: &port}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "wisp.json" {
		t.Fatalf("directory after save = %v", entries)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("mode = %v", info.Mode().Perm())
	}
	fc, err := loadFileConfig(path)
	if err != nil || fc.Port == nil || *fc.Port != port {
		t.Fatalf("saved config = %+v, %v", fc, err)
	}
	if err := saveFileConfig(filepath.Join(dir, "missing", "wisp.json"), fc); err == nil {
		t.Fatal("saved into a missing directory")
	}
}

func TestModuleAddRemoveExternal(t *testing.T) {
	clearEnv(t)
	path := filepath.Join(t.TempDir(), "wisp.json")
	var buf bytes.Buffer
	if err := runModuleCommand(path, []string{"add", "example.com/wisp/mod"}, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "wisp build") {
		t.Fatalf("add output = %q", buf.String())
	}
	fc, _ := loadFileConfig(path)
	if len(fc.ExternalModules) != 1 || fc.ExternalModules[0] != "example.com/wisp/mod" {
		t.Fatalf("external modules = %v", fc.ExternalModules)
	}
	// Adding it again is not an error and does not duplicate it.
	if err := runModuleCommand(path, []string{"add", "example.com/wisp/mod"}, &buf); err != nil {
		t.Fatal(err)
	}
	fc, _ = loadFileConfig(path)
	if len(fc.ExternalModules) != 1 {
		t.Fatalf("external modules duplicated: %v", fc.ExternalModules)
	}
	buf.Reset()
	if err := runModuleCommand(path, []string{"list"}, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "example.com/wisp/mod") || !strings.Contains(buf.String(), "testmod") {
		t.Fatalf("list output:\n%s", buf.String())
	}
	if strings.Contains(buf.String(), "not compiled into this binary") {
		t.Fatalf("list claims external module is not compiled:\n%s", buf.String())
	}
	buf.Reset()
	if err := runModuleCommand(path, []string{"info", "testmod"}, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "1.2.3") || !strings.Contains(buf.String(), "greeting") || !strings.Contains(buf.String(), "what to say") {
		t.Fatalf("info output:\n%s", buf.String())
	}
	if err := runModuleCommand(path, []string{"remove", "example.com/wisp/mod"}, &buf); err != nil {
		t.Fatal(err)
	}
	fc, _ = loadFileConfig(path)
	if len(fc.ExternalModules) != 0 {
		t.Fatalf("external module not removed: %v", fc.ExternalModules)
	}
	if err := runModuleCommand(path, []string{"add", "notapath"}, &buf); err == nil {
		t.Fatal("unknown module name accepted")
	}
}

func TestBuildMainSource(t *testing.T) {
	src := buildMainSource([]string{"example.com/a", "example.com/a", "example.com/b", "example.com/c@v1.2.3", "example.com/c"})
	for _, want := range []string{
		`"github.com/spa77k/wisp/launcher"`,
		`_ "example.com/a"`,
		`_ "example.com/b"`,
		`_ "example.com/c"`,
		"func main() { launcher.Main() }",
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("source missing %s:\n%s", want, src)
		}
	}
	if strings.Count(src, `"example.com/a"`) != 1 || strings.Count(src, `"example.com/c"`) != 1 {
		t.Fatalf("duplicate import kept:\n%s", src)
	}
	if strings.Contains(src, "@") {
		t.Fatalf("version left in an import path:\n%s", src)
	}
}

func TestBuildMainSourceEmpty(t *testing.T) {
	src := buildMainSource(nil)
	want := "import (\n\t\"github.com/spa77k/wisp/launcher\"\n)\n\nfunc main() { launcher.Main() }\n"
	if !strings.HasSuffix(src, want) {
		t.Fatalf("empty build source:\n%s", src)
	}
}

func TestParseGlobal(t *testing.T) {
	t.Setenv("WISP_CONFIG", "")
	path, rest, err := parseGlobal([]string{"--config", "my.json", "module", "list"})
	if err != nil || path != "my.json" || strings.Join(rest, " ") != "module list" {
		t.Fatalf("parseGlobal = %q %v %v", path, rest, err)
	}
	t.Setenv("WISP_CONFIG", "env.json")
	path, rest, err = parseGlobal([]string{"run"})
	if err != nil || path != "env.json" || len(rest) != 1 || rest[0] != "run" {
		t.Fatalf("parseGlobal env = %q %v %v", path, rest, err)
	}
	if _, _, err := parseGlobal([]string{"--config"}); err == nil {
		t.Fatal("missing config value accepted")
	}
}

func TestRunBuildArguments(t *testing.T) {
	t.Setenv("WISP_CONFIG", "")
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := runBuild(filepath.Join(dir, "wisp.json"), []string{"--nope"}, &buf); err == nil {
		t.Fatal("unknown flag accepted")
	}
	if err := runBuild(filepath.Join(dir, "wisp.json"), []string{"-o"}, &buf); err == nil {
		t.Fatal("missing output path accepted")
	}
}

func TestRunBuildStandaloneUsesGo(t *testing.T) {
	t.Setenv("WISP_CONFIG", "")
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	var buf bytes.Buffer
	err = runBuild(filepath.Join(dir, "wisp.json"), nil, &buf)
	if err == nil || !strings.Contains(err.Error(), "go mod") {
		t.Fatalf("build without go = %v", err)
	}
}

// go get receives the external module with its version; only the import drops it.
func TestRunBuildPassesVersionToGoGet(t *testing.T) {
	t.Setenv("WISP_CONFIG", "")
	bin := t.TempDir()
	log := filepath.Join(bin, "go.log")
	script := "#!/bin/sh\necho \"$@\" >> " + strconv.Quote(log) + "\n"
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	if err := os.WriteFile("go.mod", []byte("module github.com/spa77k/wisp\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("wisp.json", []byte(`{"externalModules": ["example.com/c@v1.2.3"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := runBuild(filepath.Join(dir, "wisp.json"), nil, &buf); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "get example.com/c@v1.2.3\n") {
		t.Fatalf("go calls:\n%s", data)
	}
}

func TestNeedsWispDependency(t *testing.T) {
	t.Setenv("WISP_CONFIG", "")
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	if !needsWispDependency() {
		t.Fatal("missing go.mod reported as having wisp")
	}
	if err := os.WriteFile("go.mod", []byte("module github.com/spa77k/wisp\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if needsWispDependency() {
		t.Fatal("wisp module reported as needing wisp")
	}
	if err := os.WriteFile("go.mod", []byte("module example.com/app\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !needsWispDependency() {
		t.Fatal("unrelated module reported as having wisp")
	}
	if err := os.WriteFile("go.mod", []byte("module example.com/app\n\ngo 1.27\n\nrequire github.com/spa77k/wisp v0.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if needsWispDependency() {
		t.Fatal("module requiring wisp reported as needing wisp")
	}
}

func TestRunCLIVersionAndHelp(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := runCLI([]string{"version"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), server.VersionRange) {
		t.Fatalf("version output = %q", out.String())
	}
	out.Reset()
	if err := runCLI([]string{"help"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"run", "module", "build"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("help missing %q:\n%s", want, out.String())
		}
	}
	if err := runCLI([]string{"nonsense"}, &out, &errOut); err == nil {
		t.Fatal("unknown command accepted")
	}
}
