# wisp

**English** | [日本語](README.ja.md) | [한국어](README.ko.md) | [简体中文](README.zh-CN.md)

wisp is a Minecraft: Java Edition server for minigames you write in Go. It handles connections, players, chunks, chat and commands so your code can focus on the game.

## When to use wisp

Choose wisp for a custom arena or event that can start from a fresh world each time; wisp itself is an empty core with no modules. You write your game as a Go module and compile it into the server. If you need Paper plugins, use a different server.

## Run the server and verify it works

Use a Java Edition **26.2, 26.3 or 26.4** client. Run the following from the repository root. Docker does not need Go on your machine; to run from source directly, install Go 1.27 or later.

**Docker, with a port reachable only from this machine:**

```sh
docker build -t wisp .
docker run -d --name wisp -p 127.0.0.1:25565:25565 wisp
docker logs wisp
```

**Go, on a machine and network you control:**

```sh
go run ./cmd/wisp
```

Wait for `Listening on` in the logs, then connect to `localhost:25565`. The bundled binary is the empty core with no modules, so the world stays empty until you compile in and enable a module or add your own game (see [Modules, wisp.json and the CLI](#modules-wispjson-and-the-cli)). Stop Docker with `docker stop wisp`, or press Ctrl+C for the Go process. The Go launcher listens on all interfaces; if you only want local access, use the Docker command above or restrict incoming access with your firewall.

## Choose who can join and what survives a restart

- **Direct connections:** leave `ONLINE_MODE=true` (the default) for Mojang account verification. `ONLINE_MODE=false` accepts unverified names; keep that for an isolated test.
- **Behind Velocity:** use modern forwarding and set the same secret on both sides. Configuring `VELOCITY_FORWARDING_SECRET` rejects direct client connections.
- **After restart:** wisp does not save the world on its own: the overworld, runtime whitelist and operator list are lost unless a module you write saves them. Set `WHITELIST` and `OPS` at startup (or in `wisp.json`) if you need the same lists on each run.

## Settings and commands to start with

Settings come from `wisp.json` and environment variables (environment variables win). `SERVER_PORT` defaults to `25565` and `MAX_PLAYERS` to `20`. `MODULES` selects compiled modules by name, separated by commas; if neither `MODULES` nor `modules` in `wisp.json` is set, modules enabled by default are loaded (none by default).

Players can run `/help`, `/list` and `/msg`. Operators can also use commands such as `/say`, `/kick` and `/stop`. RCON is off unless `RCON_PASSWORD` is set; its sessions have operator permissions, so keep the RCON port off the public Internet.

[Full settings, commands, RCON and Velocity setup](docs/reference.en.md)

## Modules, wisp.json and the CLI

Put a `wisp.json` in the working directory, or pass `--config <file>`. The file is optional; environment variables override its values. Only write the keys you want to change:

```json
{
  "port": 25565,
  "motd": "A Minecraft Server",
  "modules": {
    "mygame": { "arena": "spawn" }
  },
  "externalModules": [
    "example.com/wisp-mygame"
  ]
}
```

A `modules` table with `{}` runs no modules; leaving `modules` out loads default-enabled modules unless `MODULES` is set (none by default). Keys use the camelCase forms of the environment variables (`maxPlayers`, `viewDistance`, `onlineMode`, `whitelist`, `ops`, `rconPort`, `rconPassword`, `logDir`, and so on).

The `wisp` binary is also the module and build CLI:

```sh
wisp module add example.com/wisp-mygame
wisp build -o wisp-server         # fetch the modules and build a new binary
./wisp-server module enable mygame
./wisp-server module list         # registered modules and whether they are enabled
./wisp-server module info mygame  # description, version and settings
./wisp-server module remove example.com/wisp-mygame
```

Every module is a Go module. `wisp module add <import-path>` records the path in `externalModules` in `wisp.json`; `wisp build` fetches the modules and wisp with `go get`, generates a `main` package importing `github.com/spa77k/wisp/launcher` and the modules, and runs `go build`. Inside a Go module directory (such as a checkout of the wisp repository) it builds in that module; elsewhere it uses a temporary Go module. Enable the compiled modules by their registered name with `wisp module enable <name>`. Modules are compiled in; there is no runtime loading of Go plugins or WASM. The Docker image contains only the empty core binary; to keep data in Docker, build a binary with a module that saves it and mount a volume.

## Compile your first Go module

Create `cmd/wisp-pad/main.go` in this checkout. This example registers a module that places one stone block and sets the spawn point directly above it. To build a game around it, add callbacks such as `OnDig` or `OnTick`; call world and player APIs inside those callbacks or command handlers on the game loop.

```go
package main

import (
	"github.com/spa77k/wisp/launcher"
	"github.com/spa77k/wisp/server"
)

type pad struct{}

func (pad) Name() string { return "pad" }

func (pad) Init(s *server.Server) error {
	w := s.World()
	w.SetBlock(0, 64, 0, server.MustBlock("stone"))
	w.SetSpawn(server.Location{X: 0.5, Y: 65, Z: 0.5})
	return nil
}

func init() { server.RegisterModule("pad", func() server.Module { return pad{} }) }
func main() { launcher.Main() }
```

Stop the running server first, then run this command. Join at `localhost:25565`; you should spawn on the stone block.

```sh
MODULES=pad go run ./cmd/wisp-pad
```

Save the following as `cmd/wisp-pad/main_test.go`. The test runs the module initializer without a listener or Minecraft client. Tests in `server/` also show how to simulate blocks, digging and movement.

```go
package main

import (
	"testing"

	"github.com/spa77k/wisp/server"
)

func TestPad(t *testing.T) {
	ts, err := server.NewTestServer(server.Config{ViewDistance: 4}, pad{})
	if err != nil {
		t.Fatal(err)
	}
	if got := ts.World().Block(0, 64, 0); got != server.MustBlock("stone") {
		t.Fatalf("spawn pad block = %v, want stone", got)
	}
}
```

```sh
go test ./cmd/wisp-pad
go test ./...
```

## Troubleshoot startup or joining

- **Cannot bind the game port:** check whether another server is still running. For Go, try `SERVER_PORT=25566 go run ./cmd/wisp`. For Docker, use `-p 127.0.0.1:25566:25565` and join on port `25566`.
- **Incompatible client:** compare the version in the client launcher with the three supported Java versions above. For other versions, see protocol translation in the technical reference; verify the combination before inviting players.
- **Velocity is required or login fails:** join through the proxy if forwarding is configured; for a direct server, check that the client has signed in to its Minecraft account.

## License

[MIT](LICENSE)
