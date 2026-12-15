// Package launcher runs a server with settings from wisp.json and environment variables. A
// program that bundles modules imports their packages (which register themselves with
// server.RegisterModule) and calls Main:
//
//	package main
//
//	import (
//		"github.com/spa77k/wisp/launcher"
//		_ "example.com/mygame"
//	)
//
//	func main() { launcher.Main() }
//
// The same binary is also the CLI: wisp run, wisp module ..., wisp build.
package launcher

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	_ "time/tzdata" // so TZ works in images without zoneinfo

	"github.com/spa77k/wisp/server"
)

// Main runs the CLI and exits the process on errors.
func Main() {
	if err := runCLI(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "wisp:", err)
		os.Exit(1)
	}
}

func runCLI(args []string, stdout, stderr io.Writer) error {
	configPath, rest, err := parseGlobal(args)
	if err != nil {
		return err
	}
	if len(rest) == 0 {
		return runServer(configPath)
	}
	switch rest[0] {
	case "run":
		if len(rest) > 1 {
			return fmt.Errorf("run takes no arguments")
		}
		return runServer(configPath)
	case "module":
		return runModuleCommand(configPath, rest[1:], stdout)
	case "build":
		return runBuild(configPath, rest[1:], stdout)
	case "version", "--version", "-version":
		fmt.Fprintf(stdout, "wisp for Minecraft %s\n", server.VersionRange)
		return nil
	case "help", "--help", "-h":
		printUsage(stdout)
		return nil
	default:
		return fmt.Errorf("unknown command %q (see wisp help)", rest[0])
	}
}

func parseGlobal(args []string) (string, []string, error) {
	path := os.Getenv("WISP_CONFIG")
	if path == "" {
		path = defaultConfigFile
	}
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--config" || a == "-config" || a == "-c":
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("%s needs a file path", a)
			}
			path = args[i+1]
			i++
		case strings.HasPrefix(a, "--config="):
			path = strings.TrimPrefix(a, "--config=")
		default:
			rest = append(rest, a)
		}
	}
	return path, rest, nil
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `Usage: wisp [--config wisp.json] <command>

Commands:
  run                        Start the server (the default)
  module list                List registered modules and whether they are enabled
  module info <name>         Show a module's settings
  module enable <name>       Enable a module in wisp.json
  module disable <name>      Disable a module in wisp.json
  module add <name|path>     Enable a registered module or add an external Go module
  module remove <name|path>  Disable a module or remove an external module
  build [-o output]          Build a server with the external modules in wisp.json
  version                    Show the supported Minecraft versions

Environment variables override values from wisp.json.
`)
}

func runServer(configPath string) error {
	fc, err := loadFileConfig(configPath)
	if err != nil {
		return err
	}
	rt, err := buildRuntime(fc)
	if err != nil {
		return err
	}
	log, err := server.NewLogger(rt.logDir)
	if err != nil {
		return fmt.Errorf("log: %w", err)
	}
	defer log.Close()

	s, err := server.New(rt.server, log)
	if err != nil {
		log.Warnf("%v", err)
		return err
	}
	for _, ms := range rt.modules {
		m, err := server.NewModule(ms.name, ms.settings)
		if err != nil {
			if _, ok := server.ModuleInfoOf(ms.name); !ok {
				return fmt.Errorf("%v (registered: %s; add packages with wisp module add and wisp build)",
					err, strings.Join(server.RegisteredModules(), ", "))
			}
			return err
		}
		s.Use(m)
	}

	sig := make(chan os.Signal, 2)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sig
		s.Stop()
		<-sig
		os.Exit(1)
	}()
	go console(s)

	return s.Run()
}

// console runs commands typed on stdin.
func console(s *server.Server) {
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		lines, err := s.Execute("Server", line)
		if err != nil {
			s.Log().Warnf("%v", err)
			if errors.Is(err, server.ErrStopped) {
				return
			}
			continue
		}
		for _, l := range lines {
			s.Log().Infof("%s", l)
		}
	}
}
