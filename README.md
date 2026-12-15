# wisp

**English** | [日本語](README.ja.md) | [한국어](README.ko.md) | [简体中文](README.zh-CN.md)

wisp is a Minecraft: Java Edition server for minigames you write in Go. It handles connections, players, chunks, chat and commands so your code can focus on the game.

## When to use wisp

Choose wisp for a custom arena or event that can start from a fresh world each time; wisp itself is an empty core with no modules. Official modules in [`github.com/spa77k/wisp-modules`](https://github.com/spa77k/wisp-modules) add a small persistent world with simple fluids, falling blocks, crops and redstone, and backups. You compile its rules into the server as a Go module. If you need Paper plugins, use a different server.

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
- **After restart:** without a save module nothing is saved: the overworld, runtime whitelist and operator list are lost. With the `worldsave` module enabled, blocks, signs, spawn and time of day are saved to `world/world.json.gz` and loaded at startup; `save-all` writes the world. Set `WHITELIST` and `OPS` at startup (or in `wisp.json`) if you need the same lists on each run.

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
    "worldsave": { "dir": "world", "interval": 6000 },
    "blockupdate": { "water": true, "lava": true, "gravity": true, "crops": true, "redstone": true },
    "backup": { "backupDir": "backups", "interval": 6000, "keep": 10 }
  },
  "externalModules": [
    "github.com/spa77k/wisp-modules/worldsave",
    "github.com/spa77k/wisp-modules/blockupdate",
    "github.com/spa77k/wisp-modules/backup"
  ]
}
```

A `modules` table with `{}` runs no modules; leaving `modules` out loads default-enabled modules unless `MODULES` is set (none by default). Keys use the camelCase forms of the environment variables (`maxPlayers`, `viewDistance`, `onlineMode`, `whitelist`, `ops`, `rconPort`, `rconPassword`, `logDir`, and so on).

The `wisp` binary is also the module and build CLI:

```sh
wisp module add github.com/spa77k/wisp-modules/worldsave
wisp module add github.com/spa77k/wisp-modules/blockupdate
wisp module add github.com/spa77k/wisp-modules/backup
wisp build -o wisp-server         # fetch the modules and build a new binary
./wisp-server module enable worldsave
./wisp-server module enable blockupdate
./wisp-server module enable backup
./wisp-server module list         # registered modules and whether they are enabled
./wisp-server module info backup  # description, version and settings
./wisp-server module remove github.com/spa77k/wisp-modules/backup
```

Official modules (separate repository [`spa77k/wisp-modules`](https://github.com/spa77k/wisp-modules)):

- **`worldsave`**: saves blocks, signs, spawn and time to `world/world.json.gz`, loads it at startup, saves periodically (`interval`, default 6000 ticks), on `/save-all` and on stop. `/save-off` pauses automatic saves and `/save-on` resumes them; stopping still saves.
- **`blockupdate`**: vanilla-style block updates. Water and lava flow, fall, dry up, form water sources, fill waterlogged blocks and react with each other (obsidian, cobblestone, stone). Sand, red sand, gravel, suspicious sand/gravel, concrete powder and anvils fall; concrete powder hardens in water. Crops grow with farmland, light and moisture rules (wheat, carrots, potatoes, beetroots, torchflower, pitcher crop, pumpkin/melon stems, nether wart, cocoa, sweet berries, sugar cane, cactus, bamboo, kelp, vines and more), with bone meal, farmland drying, leaf decay, grass spread, ice melting, copper oxidation and fire. Unsupported blocks and fences, walls and panes update their shapes. Redstone covers wire strength/decay/connections, torches with burnout, levers, buttons, pressure plates, repeater delays/locking, comparators (compare/subtract), observers, lamps, daylight detectors, targets, copper bulbs, dispenser/dropper triggers, doors/trapdoors/fence gates and TNT ignition. Pistons push and pull with the 12-block limit, sticky blocks and immovable blocks. Players can place and break blocks and use buckets, bone meal and flint and steel while enabled. Block entities and inventories (chests, hoppers, dispensers' items), sapling tree growth and TNT block destruction are not implemented.
- **`backup`**: saves world snapshots to `<backupDir>/world-<time>.json.gz` (same format as `worldsave`) every `interval` ticks while automatic saving is on and keeps `keep` of them. Operators can run `/backup`, `/backup list` and `/rollback [name]`; a rollback first saves the current world as a `pre-restore` backup.

Every module is a Go module. `wisp module add <import-path>` records the path in `externalModules` in `wisp.json`; `wisp build` fetches the modules and wisp with `go get`, generates a `main` package importing `github.com/spa77k/wisp/launcher` and the modules, and runs `go build`. Inside a Go module directory (such as a checkout of the wisp repository) it builds in that module; elsewhere it uses a temporary Go module. Enable the compiled modules by their registered name with `wisp module enable <name>`. Modules are compiled in; there is no runtime loading of Go plugins or WASM. The Docker image contains only the empty core binary; for a saved world in Docker, run a binary built with `worldsave` and mount a volume such as `-v wisp-world:/data/world`.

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
