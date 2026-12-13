# wisp

**English** | [日本語](README.ja.md)

A featherweight Minecraft: Java Edition server written in Go, using only the standard library.

| | |
|---|---|
| Binary | 8.3 MB |
| Docker image | 14.7 MB (`FROM scratch`) |
| Memory while idle | 9 MB |
| Startup | about 40 ms |

Measured on an Apple M4 (macOS, arm64) with the bundled `spleef` module, offline mode and no players: the binary built as in the `Dockerfile`, memory as the resident set size 10 seconds after start, startup as the time until the port accepts connections (median of 5 runs).

The server has no gameplay of its own. It handles the parts every server needs (login, the world, players, chat, commands, RCON, logs), and games are added as **modules**: Go packages compiled into the server. The included `spleef` module is a small example.

- Minecraft **26.2, 26.3 and 26.4** (protocol 776, 777 and 778); each client uses its own protocol
- Runs on its own (online or offline mode) or behind [Velocity](https://papermc.io/software/velocity) with modern forwarding
- RCON replies match vanilla, so tools written for vanilla or Paper servers keep working

## Features

- **Login**: online mode (Mojang authentication and encryption), offline mode, or Velocity modern forwarding. A client that sends more than 500 packets a second on average (over 7 seconds) is disconnected
- **World**: one in-memory overworld (height -64 to 319). It starts empty and is never saved. Modules set blocks by state id or by name (`stone`, `minecraft:snow_block`). Chunks within the view distance are sent around each player and updated as they move, with sky and block light worked out from the vanilla light values of each block
- **Players**: players see each other and each other's movement. The player list shows each player's ping. A player can hide another player's body from one viewer (`HidePlayer`), and sneaking, sprinting, invisibility, glowing and the skin layers are shown to the others
- **Entities**: modules spawn armor stands, villagers, dropped items, projectiles, fireworks, falling blocks, primed TNT, display and interaction entities (each with the entity type ids, metadata, equipment, teleport, movement and velocity packets of that client's version). Players see the entities within their view distance, and `ShowOnlyTo`/`HideFrom` hide one from some of them. The server moves the entities that have physics with the vanilla gravity and drag and stops them at blocks, players pick dropped items up, projectiles report what they hit to `ProjectileHandler`, and a TNT's fuse ends in an explosion
- **Chat**: unsigned chat, broadcast as `<name> message`, with join and leave messages. Messages over 256 characters, control characters and the section sign (`§`) disconnect the player, and so does spamming, as in vanilla
- **Items and menus**: item stacks with the data components of each version (custom names, lore, enchantments, potions, player heads, food and more), player inventories with hand and armor, and chest-like menus. A menu can be read-only (it reports clicks and keeps its items) or a storage container that players move items in and out of, with the vanilla rules (shift-click, number keys, dragging, dropping); one menu shown to several players stays the same for all of them
- **Commands**: built-in commands with vanilla replies, plus commands that modules register. Clients get a command tree, so they recognize the commands
- **RCON** and an `rcon-cli` tool in the Docker image
- **Logs**: printed to stdout and written to `latest.log`. As on Paper, the previous `latest.log` is archived as `<date>-<n>.log.gz` at startup and when the date changes
- **Shutdown**: on SIGINT or SIGTERM, players are disconnected with "Server closed" before the server exits
- **Console**: commands typed on stdin run as the console

### Limitations

- Clients older than 26.2 or newer than 26.4 need ViaVersion on the proxy (see [Behind Velocity](#behind-velocity))
- Nothing is saved: not the world, the whitelist or the operator list. The whitelist can only be turned on or off while the server runs
- No damage
- No packet compression
- One world

## Quick start

Build and run with Docker:

```sh
docker build -t wisp .
docker run -d --name wisp -p 25565:25565 -e ONLINE_MODE=false wisp
```

Connect with a 26.2, 26.3 or 26.4 client to `localhost`. With `ONLINE_MODE=false` anyone can join under any name; leave it out to verify accounts with Mojang.

Or run it with Go:

```sh
ONLINE_MODE=false go run ./cmd/wisp
```

The server logs `Listening on ...` when it is ready.

## Configuration

Settings are read from environment variables.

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
| `MODULES` | `spleef` | Comma-separated modules to load |
| `TZ` | (system) | Time zone for log timestamps. Time zone data is built in |

Operators can always join, even when they are not on the whitelist.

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
| `save-all [flush]`, `save-on`, `save-off` | operators | Reply like vanilla; nothing is written to disk |
| `stop` | operators | Stops the server |

Targets are a player name, `@a` (everyone), or `@s`/`@p` (the sender). The `minecraft:` prefix is accepted, as in `minecraft:kick @a`. The console and RCON count as operators.

## RCON

Set `RCON_PASSWORD` to turn RCON on. Commands sent over RCON run as an operator named `Rcon`, and replies come back as plain English text.

The Docker image includes `rcon-cli`. It reads `RCON_HOST` (default `localhost`), `RCON_PORT` and `RCON_PASSWORD`, or the flags `--host`, `--port` and `--password`. With arguments it runs one command; without them it reads commands from stdin.

```sh
docker run -d --name wisp -p 25565:25565 -e RCON_PASSWORD=change-me wisp
docker exec wisp rcon-cli list
# There are 0 of a max of 20 players online:
```

## Behind Velocity

1. In `velocity.toml`, set `player-info-forwarding-mode = "modern"`.
2. Start the server with `VELOCITY_FORWARDING_SECRET` set to the same secret as Velocity's forwarding secret.
3. Add the server to `[servers]` in `velocity.toml`.

Players who connect to the server directly are refused with "This server requires you to connect with Velocity." Velocity verifies accounts, and the server uses the profile and IP address that Velocity forwards.

### Older and newer clients, and Bedrock players (Geyser)

The server speaks 26.2 to 26.4. Install [ViaVersion](https://viaversion.com/) on Velocity to let older or newer Java clients join.

For Bedrock players, install Geyser and Floodgate on Velocity. Geyser connects as the newest Java version; when that is newer than 26.4, it also needs ViaVersion on Velocity. Bedrock players arrive with their Floodgate UUID and name.

A real Bedrock client has not been tested.

## Writing a module

A module is any type with a `Name` method. The server calls it through these optional interfaces:

| Interface | Called |
| --- | --- |
| `Initializer` | Once before the server starts listening. Build the world and register commands here |
| `JoinHandler` | After a player has spawned |
| `QuitHandler` | After a player has left |
| `MoveHandler` | After a player moved or turned. If the handler teleports the player, the move is not passed to later modules or other players |
| `DigHandler` | When a player starts, cancels or finishes breaking a block. Blocks change only if a handler changes them |
| `ChatHandler` | Before a chat message is broadcast. Return `true` to stop the broadcast |
| `TickHandler` | Once per tick (20 per second) |
| `StopHandler` | When the server is stopping |

All callbacks run on the single game loop goroutine, and every method of `Server`, `World` and `Player` must be called from that goroutine: from a callback or from a command's `Run`.

This is the included `spleef` module, shortened:

```go
package spleef

import "github.com/spa77k/wisp/server"

type Spleef struct {
	s    *server.Server
	snow server.BlockState
}

func New() *Spleef { return &Spleef{snow: server.MustBlock("snow_block")} }

func (g *Spleef) Name() string { return "spleef" }

func (g *Spleef) Init(s *server.Server) error {
	g.s = s
	s.World().SetSpawn(server.Location{X: 0.5, Y: 65, Z: 0.5})
	s.World().Fill(-24, 64, -24, 23, 64, 23, g.snow)
	return nil
}

// A block breaks as soon as a player starts digging it.
func (g *Spleef) OnDig(p *server.Player, d server.Dig) {
	if d.Status == server.DigStarted && g.s.World().Block(d.X, d.Y, d.Z) == g.snow {
		g.s.World().SetBlock(d.X, d.Y, d.Z, server.Air)
	}
}

// Players who fall return to the spawn.
func (g *Spleef) OnMove(p *server.Player) {
	if p.Location().Y < 40 {
		p.Teleport(g.s.World().Spawn())
		g.s.Broadcast(server.Text(p.Name() + " fell"))
	}
}
```

To make a module available, add it to the `modules` map in `cmd/wisp/main.go`, then list its name in `MODULES`:

```go
var modules = map[string]func() server.Module{
	"spleef": func() server.Module { return spleef.New() },
}
```

Modules can add commands with `Server.RegisterCommand`:

```go
s.RegisterCommand(server.Command{
	Name:  "hello",
	Usage: "[name]",
	Run: func(c *server.CommandContext) error {
		c.Reply(server.Text("Hello, " + c.Sender.Name()))
		return nil
	},
})
```

Messages are `Component` values. `server.Text` makes literal text and `server.Translate` makes a translated message that each client shows in its own language.

### Testing a module

`server.NewTestServer` runs the server without a network or game loop. Each method handles one event right away:

```go
ts, _ := server.NewTestServer(server.Config{}, spleef.New())
p := ts.Join("Alex")
ts.Dig(p, 0, 64, 0, server.DigStarted)
ts.Move(p, 3, 39, 4)
ts.Tick(2400)
msgs := ts.Messages(p) // chat the player received, as plain text
```

It also has `Quit`, `Chat`, `Command` and `Console`. See `games/spleef/spleef_test.go` for complete tests.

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

## License

MIT. See [LICENSE](LICENSE).
