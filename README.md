# wisp

**English** | [日本語](README.ja.md) | [한국어](README.ko.md) | [简体中文](README.zh-CN.md)

A small Minecraft: Java Edition server for building custom minigames in Go. Use the included Spleef module to try it locally, or compile your own game into the server.

## Try the Spleef server locally

Run either command sequence from the repository root. With Go, use Go 1.27 or newer. With Docker, no local Go installation is needed.

**Docker**

```sh
docker build -t wisp .
docker run -d --name wisp -p 127.0.0.1:25565:25565 wisp
docker logs wisp
```

**Go**

```sh
go run ./cmd/wisp
```

When the log says `Listening on …`, connect to `localhost:25565` from Java Edition 26.2, 26.3, or 26.4. Dig the snow to try Spleef; falling sends you back to spawn. Stop the Docker server with `docker stop wisp`, or press Ctrl+C for the Go process.

## Use wisp for a custom game, not a persistent world

The world is a single in-memory overworld. World changes, the whitelist and the operator list are not saved. wisp does not implement the full vanilla survival server or load Paper plugins.

Mojang authentication is on by default. Leave it on for direct connections. Behind Velocity, use modern forwarding and the same forwarding secret on both sides. Do not expose RCON to the public Internet.

## Run and configure the server

Set environment variables before startup. The bundled executable loads Spleef by default; `MODULES` selects from the modules compiled into that executable.

- `SERVER_PORT`: `25565`
- `MAX_PLAYERS`: `20`
- `ONLINE_MODE`: `true`
- `MODULES`: `spleef`

[Full configuration, commands, RCON and Velocity](docs/reference.en.md)

## Write and test a Go module

[Spleef](games/spleef/spleef.go) · [launcher](launcher/launcher.go)

Start with the Spleef code. Register your module in its package with `server.RegisterModule`, import that package in an executable that calls `launcher.Main`, and select it with `MODULES` if you need a subset. Call world and player APIs from the server’s game loop, such as a module callback or a command handler.

Use `server.NewTestServer` to test a module without opening a network listener. Run all Go tests with:

```sh
go test ./...
```

[Spleef tests](games/spleef/spleef_test.go)

## License

[MIT](LICENSE)
