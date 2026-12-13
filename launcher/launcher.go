// Package launcher runs a server with settings from environment variables. A program that
// bundles modules imports their packages (which register themselves with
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
package launcher

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // so TZ works in images without zoneinfo

	"github.com/spa77k/wisp/server"
)

// Main reads the settings, starts the server with the modules named in MODULES (default: every
// registered module) and returns when it stops. It exits the process on errors.
func Main() {
	log, err := server.NewLogger(env("LOG_DIR", "logs"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "log:", err)
		os.Exit(1)
	}
	defer log.Close()

	whitelist := list(os.Getenv("WHITELIST"))
	cfg := server.Config{
		Addr:           "0.0.0.0:" + env("SERVER_PORT", "25565"),
		MOTD:           env("MOTD", "A Minecraft Server"),
		MaxPlayers:     envInt("MAX_PLAYERS", 20),
		MaxConnections: envInt("MAX_CONNECTIONS", 0),
		LoginThrottle:  time.Duration(envInt("LOGIN_THROTTLE_MS", 1000)) * time.Millisecond,
		OnlineMode:     !strings.EqualFold(os.Getenv("ONLINE_MODE"), "false"),
		SessionServer:  os.Getenv("SESSION_SERVER"),
		VelocitySecret: os.Getenv("VELOCITY_FORWARDING_SECRET"),
		ViewDistance:   envInt("VIEW_DISTANCE", 8),
		Whitelist:      whitelist,
		WhitelistOn:    len(whitelist) > 0,
		Ops:            list(os.Getenv("OPS")),
		RCONAddr:       "0.0.0.0:" + env("RCON_PORT", "25575"),
		RCONPassword:   os.Getenv("RCON_PASSWORD"),
	}
	s, err := server.New(cfg, log)
	if err != nil {
		log.Warnf("%v", err)
		os.Exit(1)
	}
	names := list(os.Getenv("MODULES"))
	if len(names) == 0 {
		names = server.RegisteredModules()
	}
	for _, name := range names {
		m, ok := server.RegisteredModule(name)
		if !ok {
			log.Warnf("unknown module %q (registered: %s)", name, strings.Join(server.RegisteredModules(), ", "))
			os.Exit(1)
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

	if err := s.Run(); err != nil {
		log.Warnf("%v", err)
		os.Exit(1)
	}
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

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	v, err := strconv.Atoi(os.Getenv(key))
	if err != nil || v < 0 {
		return def
	}
	return v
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
