package launcher

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spa77k/wisp/server"
)

func runModuleCommand(configPath string, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: wisp module list|info|enable|disable|add|remove ...")
	}
	fc, err := loadFileConfig(configPath)
	if err != nil {
		return err
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "list":
		return moduleList(fc, out)
	case "info":
		if len(rest) != 1 {
			return errors.New("usage: wisp module info <name>")
		}
		return moduleInfo(rest[0], out)
	case "enable":
		if len(rest) != 1 {
			return errors.New("usage: wisp module enable <name>")
		}
		return moduleEnable(configPath, fc, rest[0], out)
	case "disable":
		if len(rest) != 1 {
			return errors.New("usage: wisp module disable <name>")
		}
		return moduleDisable(configPath, fc, rest[0], out)
	case "add":
		if len(rest) != 1 {
			return errors.New("usage: wisp module add <name|import-path>")
		}
		return moduleAdd(configPath, fc, rest[0], out)
	case "remove":
		if len(rest) != 1 {
			return errors.New("usage: wisp module remove <name|import-path>")
		}
		return moduleRemove(configPath, fc, rest[0], out)
	default:
		return fmt.Errorf("unknown module command %q (see wisp help)", sub)
	}
}

func moduleList(fc *FileConfig, out io.Writer) error {
	settings, err := moduleSettings(fc)
	if err != nil {
		return err
	}
	enabled := map[string]bool{}
	for _, ms := range settings {
		enabled[ms.name] = true
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "MODULE\tVERSION\tSTATE\tDESCRIPTION")
	known := map[string]bool{}
	for _, info := range server.ModuleInfos() {
		known[info.Name] = true
		state := "disabled"
		if enabled[info.Name] {
			state = "enabled"
		}
		version := info.Version
		if version == "" {
			version = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", info.Name, version, state, info.Description)
	}
	for _, ms := range settings {
		if known[ms.name] {
			continue
		}
		fmt.Fprintf(tw, "%s\t-\tmissing\tnot compiled into this binary; run wisp build\n", ms.name)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if len(fc.ExternalModules) > 0 {
		fmt.Fprintln(out, "External modules in wisp.json:")
		for _, path := range fc.ExternalModules {
			fmt.Fprintf(out, "  %s\n", path)
		}
	}
	return nil
}

func moduleInfo(name string, out io.Writer) error {
	info, ok := server.ModuleInfoOf(name)
	if !ok {
		return fmt.Errorf("unknown module %q (registered: %s)", name, strings.Join(server.RegisteredModules(), ", "))
	}
	fmt.Fprintf(out, "%s", info.Name)
	if info.Version != "" {
		fmt.Fprintf(out, " %s", info.Version)
	}
	fmt.Fprintln(out)
	if info.Description != "" {
		fmt.Fprintln(out, info.Description)
	}
	if len(info.Settings) == 0 {
		fmt.Fprintln(out, "No settings.")
		return nil
	}
	fmt.Fprintln(out, "Settings:")
	for _, s := range info.Settings {
		fmt.Fprintf(out, "  %s (default: %v)", s.Name, s.Default)
		if s.Description != "" {
			fmt.Fprintf(out, " - %s", s.Description)
		}
		fmt.Fprintln(out)
	}
	return nil
}

func requireRegistered(name string) error {
	if _, ok := server.ModuleInfoOf(name); !ok {
		return fmt.Errorf("unknown module %q (registered: %s; external modules need wisp build first)",
			name, strings.Join(server.RegisteredModules(), ", "))
	}
	return nil
}

func moduleEnable(configPath string, fc *FileConfig, name string, out io.Writer) error {
	if err := requireRegistered(name); err != nil {
		return err
	}
	table := effectiveModuleTable(fc)
	if _, ok := table[name]; ok {
		fmt.Fprintf(out, "%s is already enabled\n", name)
		return nil
	}
	table[name] = map[string]any{}
	setModuleTable(fc, table)
	if err := saveFileConfig(configPath, fc); err != nil {
		return err
	}
	fmt.Fprintf(out, "enabled %s\n", name)
	return nil
}

func moduleDisable(configPath string, fc *FileConfig, name string, out io.Writer) error {
	if err := requireRegistered(name); err != nil {
		return err
	}
	table := effectiveModuleTable(fc)
	if _, ok := table[name]; !ok {
		fmt.Fprintf(out, "%s is already disabled\n", name)
		return nil
	}
	delete(table, name)
	setModuleTable(fc, table)
	if err := saveFileConfig(configPath, fc); err != nil {
		return err
	}
	fmt.Fprintf(out, "disabled %s\n", name)
	return nil
}

func looksLikeImportPath(s string) bool {
	return !strings.ContainsAny(s, " \t\r\n") && (strings.Contains(s, "/") || strings.Contains(s, "."))
}

func moduleAdd(configPath string, fc *FileConfig, arg string, out io.Writer) error {
	if _, ok := server.ModuleInfoOf(arg); ok {
		return moduleEnable(configPath, fc, arg, out)
	}
	if !looksLikeImportPath(arg) {
		return fmt.Errorf("unknown module %q (registered: %s)", arg, strings.Join(server.RegisteredModules(), ", "))
	}
	if slices.Contains(fc.ExternalModules, arg) {
		fmt.Fprintf(out, "%s is already an external module; run wisp build\n", arg)
		return nil
	}
	fc.ExternalModules = append(fc.ExternalModules, arg)
	if err := saveFileConfig(configPath, fc); err != nil {
		return err
	}
	fmt.Fprintf(out, "added external module %s\nrun wisp build, then enable it by its module name with wisp module enable <name>\n", arg)
	return nil
}

func moduleRemove(configPath string, fc *FileConfig, arg string, out io.Writer) error {
	changed := false
	if idx := slices.Index(fc.ExternalModules, arg); idx >= 0 {
		fc.ExternalModules = slices.Delete(fc.ExternalModules, idx, idx+1)
		changed = true
	}
	table := effectiveModuleTable(fc)
	if _, ok := table[arg]; ok {
		delete(table, arg)
		setModuleTable(fc, table)
		changed = true
	}
	if !changed {
		if _, ok := server.ModuleInfoOf(arg); ok {
			fmt.Fprintf(out, "%s is already disabled\n", arg)
			return nil
		}
		return fmt.Errorf("unknown module %q", arg)
	}
	if err := saveFileConfig(configPath, fc); err != nil {
		return err
	}
	fmt.Fprintf(out, "removed %s\n", arg)
	return nil
}
