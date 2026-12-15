# wisp technical reference

[README](../README.md) · [日本語](reference.ja.md)

## Earlier benchmark

The original README recorded an 8.3 MB binary, a 14.7 MB `scratch` image, 9 MB idle RSS and roughly 40 ms to listen. Those measurements used an Apple M4 (macOS, arm64) with the Spleef example module then bundled, offline mode and no players. RSS was checked after 10 seconds; startup was the median of five runs. These are historical measurements, not requirements or current benchmarks.

## Configuration

Settings are read from `wisp.json` in the working directory (or the file passed with `--config <file>`, or `WISP_CONFIG`), then overridden by environment variables. The file is optional. Its keys are the camelCase forms of the variables below (`port` for `SERVER_PORT`, `motd`, `maxPlayers`, `maxConnections`, `loginThrottleMs`, `onlineMode`, `sessionServer`, `velocityForwardingSecret`, `viewDistance`, `whitelist`, `ops`, `rconPort`, `rconPassword`, `logDir`), plus `modules` and `externalModules`.

| Variable | Default | Meaning |
| --- | --- | --- |
| `SERVER_PORT` | `25565` | Game port |
| `MOTD` | `A Minecraft Server` | Description in the server list |
| `MAX_PLAYERS` | `20` | Players allowed online at once |
| `MAX_CONNECTIONS` | `MAX_PLAYERS` + 50 | Open connections, including server list pings and logins in progress |
| `LOGIN_THROTTLE_MS` | `1000` | Minimum time between logins from one IP. `0` turns it off. Not used behind Velocity |
| `ONLINE_MODE` | `true` | `false` turns off Mojang authentication |
| `SESSION_SERVER` | Mojang's | Session server used in online mode |
| `VELOCITY_FORWARDING_SECRET` | (empty) | When set, only players forwarded by Velocity can join |
| `VIEW_DISTANCE` | `8` | In chunks, at most 32 |
| `WHITELIST` | (empty) | Comma-separated names or UUIDs. When set, the whitelist is on from the start |
| `OPS` | (empty) | Comma-separated names or UUIDs of operators |
| `RCON_PORT` | `25575` | RCON port |
| `RCON_PASSWORD` | (empty) | RCON is off while this is empty |
| `LOG_DIR` | `logs` | Log directory (`/data/logs` in the Docker image) |
| `MODULES` | (none) | Comma-separated modules to load. When unset, modules enabled by default are loaded (none by default) |
| `TZ` | (system) | Time zone for log timestamps. Time zone data is built in |

Operators can always join, even when they are not on the whitelist.

In `wisp.json`, `modules` maps module names to their settings. When `modules` is present, only those modules run (`{}` runs none); when it is absent, `MODULES` or the default-enabled modules (none by default) are used. Settings are validated when the server starts: an unknown module, unknown setting or wrong value type stops startup with an error.

## Modules, wisp.json and the CLI

```json
{
  "port": 25565,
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

Official modules (separate repository [`github.com/spa77k/wisp-modules`](https://github.com/spa77k/wisp-modules)):

| Module | Settings (default) | Notes |
| --- | --- | --- |
| `worldsave` | `dir` (`world`), `interval` (6000) | Saves blocks, signs, spawn and time to `<dir>/world.json.gz`. Loads at startup; saves every `interval` ticks while automatic saving is on, on `/save-all` and on stop. `interval` `0` turns periodic saving off |
| `blockupdate` | `water`, `lava`, `gravity`, `crops`, `redstone` (all `true`) | Vanilla-style block updates: fluids with source formation, waterlogging and water/lava mixing; falling sand, gravel, concrete powder and anvils; crops with farmland, light, moisture and bone meal, plus leaf decay, grass spread, ice, copper oxidation and fire; support and connection shapes; redstone wire, torches, levers, buttons, pressure plates, repeaters, comparators, observers, lamps, daylight detectors, targets, copper bulbs, dispenser/dropper triggers, doors/trapdoors/fence gates and TNT ignition; pistons with the 12-block limit and sticky blocks. Players can place and break blocks and use buckets. Block entities/inventories, sapling tree growth and TNT block destruction are not implemented |
| `backup` | `backupDir` (`backups`), `interval` (6000), `keep` (10) | Writes world snapshots to `<backupDir>/world-<time>.json.gz` (same format as `worldsave`) every `interval` ticks while automatic saving is on, keeping `keep` files (`0` keeps all). Operators get `/backup`, `/backup list` and `/rollback [name]`; a rollback first saves the current world as a `pre-restore` backup. Snapshots use the server's in-memory world |

The `wisp` binary is also a CLI:

```sh
wisp [--config wisp.json] run                 # default command
wisp module list                              # registered modules and their state
wisp module info <name>                       # version, description and settings
wisp module enable <name>                     # enables in wisp.json
wisp module disable <name>                    # disables in wisp.json
wisp module add <name|import-path>            # registered name enables; import path adds an external module
wisp module remove <name|import-path>         # disables a module or removes an external import
wisp build [-o output]                        # default output: wisp-server
```

Every module is a Go module; the official ones live in [`github.com/spa77k/wisp-modules`](https://github.com/spa77k/wisp-modules) (`worldsave`, `blockupdate`, `backup`). `wisp module add <import-path>` records the path in `externalModules` in `wisp.json`. `wisp build` fetches wisp and those modules with `go get`, generates a `main` package importing `github.com/spa77k/wisp/launcher` and the modules, and runs `go build`. Inside a Go module directory (such as a checkout of the wisp repository) it builds in that module; in a directory without `go.mod` it creates a temporary Go module. Enable the resulting modules by their registered name. Modules are compiled into the binary; wisp does not load Go plugins, scripts or WASM at runtime.

## Commands

| Command | Who | Notes |
| --- | --- | --- |
| `help`, `?` | everyone | Lists the commands the sender may use |
| `list` | everyone | `There are N of a max of M players online: ...` |
| `msg`, `tell`, `w` `<player> <message>` | everyone | Private message |
| `say <message>` | operators | Broadcasts `[sender] message` |
| `tellraw <targets> <json>` | operators | Sends a JSON text component |
| `kick <targets> [reason]` | operators | |
| `gamemode <mode> [targets]` | operators | `survival`, `creative`, `adventure`, `spectator` or `0`-`3` |
| `tp`, `teleport` | operators | `<x> <y> <z>`, `<player>`, `<targets> <x> <y> <z>` or `<targets> <player>`. `~` means relative |
| `whitelist on\|off\|list` | operators | |
| `tps` | operators | 1, 5 and 15 minute averages, measured like Paper |
| `save-all [flush]`, `save-on`, `save-off` | operators | Reply like vanilla. `save-all` calls `OnSave` on save modules (`flush` asks them to sync to disk); `save-on`/`save-off` toggle automatic saving. Without a save module nothing is written |
| `stop` | operators | Stops the server |

Targets are a player name, `@a` (everyone), or `@s`/`@p` (the sender). The `minecraft:` prefix is accepted, as in `minecraft:kick @a`. The console and RCON count as operators.

## RCON

Set `RCON_PASSWORD` to turn RCON on. Commands sent over RCON run as an operator named `Rcon`, and replies come back as plain English text.

The Docker image includes `rcon-cli`. It reads `RCON_HOST` (default `localhost`), `RCON_PORT` and `RCON_PASSWORD`, or the flags `--host`, `--port` and `--password`. With arguments it runs one command; without them it reads commands from stdin.

Set a password in your local `RCON_PASSWORD` environment variable before running the example. The game port is loopback-only and the RCON port is not published.

```sh
docker run -d --name wisp -p 127.0.0.1:25565:25565 -e RCON_PASSWORD wisp
docker exec wisp rcon-cli list
# There are 0 of a max of 20 players online:
```

## Behind Velocity

1. In `velocity.toml`, set `player-info-forwarding-mode = "modern"`.
2. Start the server with `VELOCITY_FORWARDING_SECRET` set to the same secret as Velocity's forwarding secret.
3. Add the server to `[servers]` in `velocity.toml`.

Players who connect to the server directly are refused with "This server requires you to connect with Velocity." Velocity verifies accounts, and the server uses the profile and IP address that Velocity forwards.

### Protocol translation and Bedrock

For Java versions outside wisp's supported range, use a compatible protocol translator on Velocity and verify the exact client/proxy versions you plan to use. For Bedrock, consult the Geyser and Floodgate compatibility documentation. The repository does not document a real Bedrock client test.

## Writing modules

Modules register themselves with `server.RegisterModule` or, to declare metadata and settings for `wisp module info` and `wisp.json`, with `server.RegisterModuleInfo`:

```go
func init() {
	server.RegisterModuleInfo(server.ModuleInfo{
		Name: "mymod", Version: "1.0.0", Description: "Does something",
		Settings: []server.SettingInfo{{Name: "radius", Default: 8, Description: "Effect radius"}},
	}, func(st server.Settings) (server.Module, error) {
		return New(st.Int("radius", 8)), nil
	})
}
```

The launcher passes settings from `wisp.json` as `server.Settings` and rejects unknown keys or wrong types before the module is created. Besides the handlers in `server/module.go` and `server/events.go`, a module can implement `BlockChangeHandler` (`OnBlockChange` after any block change), `BlockTickHandler` (`OnBlockTick` for ticks scheduled with `World.ScheduleBlockTick`), `WorldRestoreHandler` (`OnWorldRestore` after `World.Restore`) and `SaveHandler` (`OnSave` called by `/save-all`). `World.Snapshot` and `World.Restore` copy blocks, signs, spawn point and time of day in and out of a `server.WorldSnapshot`. `Server.TickCount` returns the tick number and `Server.AutoSave` reports whether `/save-on` is active. All of these run on the game loop; a block-change handler should schedule a block tick instead of changing the same block synchronously.

## Development

```sh
go test ./...
```

The packet ids (`server/packets_gen.go`) and the block tables are generated from the vanilla
data generator's reports (`generated/reports/packets.json` and `blocks.json`) of 26.2, 26.3 and 26.4:

```sh
node tools/genpackets.js <refs dir>       # server/packets_gen.go
node tools/genids.js <refs dir>           # server/ids_<version>.txt.gz (static registry ids)
node tools/genblocks.js <26.4 blocks.json>  # server/blocks.tsv
node tools/genblockmaps.js <26.4 blocks.json> <26.2 blocks.json> <26.3 blocks.json>
node tools/genitemmeta.js <item.json>       # server/itemstack.tsv (items that do not stack to 64)
```

`server/blocklight.bin` (the light each block state gives off and how much it dims light) is
written by `tools/genlight/GenLight.java`, which loads the 26.4 server jar unpacked from the
bundler (`META-INF/versions/26.4/server-26.4.jar` and the jars under `META-INF/libraries`).
Run it in the directory the bundler was unpacked to:

```sh
java -cp "META-INF/versions/26.4/server-26.4.jar:$(find META-INF/libraries -name '*.jar' | tr '\n' :)" <repo>/tools/genlight/GenLight.java <repo>/server/blocklight.bin
```

`server/itemstack.tsv` comes from the item data Minestom uses, which its generator reads from
the vanilla server: `net/minestom/data/item.json` in the `net.minestom:data` jar of the matching
version (26.4-rv1 for 26.4).

The registry data (`server/registry_26.*_full.bin` and `_names.bin`) is captured from each
vanilla server by `tools/captureregistry`, once answering the known packs request with
`minecraft:core` and once with nothing:

```sh
go run ./tools/captureregistry -addr 127.0.0.1:25565 -version 26.4 -protocol 778 -known
go run ./tools/captureregistry -addr 127.0.0.1:25565 -version 26.4 -protocol 778 -known=false
```

`check/viaproxy.js` runs the mineflayer checks through ViaProxy for 26.2 and 26.3 (ViaProxy
does not know 26.4 yet; `go test ./...` covers its login and packets).
`check/inventory/viaproxy.js` does the same for items and menus, using the check module in
`check/inventorycheck` (start the server with
`go run ./check/inventorycheck/cmd/wisp-inventory-check` and `SERVER_PORT=25584`).

`check/entity/viaproxy.js` does the same for entities: it starts `go run ./check/entity` first
(another port is fine, `SERVER_PORT=25583 go run ./check/entity`) and looks at the armor stand,
dropped item, display and interaction entities, a TNT explosion, an ender pearl hitting a wall,
attacks and right clicks on entities, and a hidden player.
