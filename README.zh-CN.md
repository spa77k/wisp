# wisp

[English](README.md) | [日本語](README.ja.md) | [한국어](README.ko.md) | **简体中文**

wisp 是一个用于运行 Go 自定义小游戏的 Minecraft Java 版服务器。可以先在本地试玩内置的 Spleef，再把自己的游戏作为模块编译到服务器中。

## 在本地试玩 Spleef

在仓库根目录选择 Docker 或 Go。直接运行需要 Go 1.27 或更新版本；用 Docker 不需要在本机安装 Go。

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

日志出现 `Listening on …` 后，使用 Java 版 26.2、26.3 或 26.4 连接 `localhost:25565`。挖掉雪块即可破坏脚下的平台，掉下去后会回到出生点。Docker 服务器用 `docker stop wisp` 停止；用 Go 启动时按 Ctrl+C。

## 不适用于需要保存世界的服务器

服务器只在内存中运行一个主世界。世界改动、白名单和管理员名单都不会保存。wisp 不提供完整的原版生存服务器功能，也不能加载 Paper 插件。

直接连接时请保留默认开启的 Mojang 账户验证。通过 Velocity 连接时使用现代转发（modern forwarding），并在两端配置同一转发密钥。不要把 RCON 端口暴露到公网。

## 修改服务器设置

在启动前设置环境变量。内置的可执行文件默认加载 Spleef；`MODULES` 只能选择已编译到该程序中的模块。

- `SERVER_PORT`: `25565`
- `MAX_PLAYERS`: `20`
- `ONLINE_MODE`: `true`
- `MODULES`: `spleef`

[查看环境变量、命令、RCON 和 Velocity 的完整设置（英文）](docs/reference.en.md)

## 编写和测试 Go 模块

[Spleef](games/spleef/spleef.go) · [launcher](launcher/launcher.go)

可以从 Spleef 源码入手。在模块包内调用 `server.RegisterModule` 注册模块，再在调用 `launcher.Main` 的程序中导入这个包。只想启用部分模块时，用 `MODULES` 选择。在模块回调或命令处理器等服务器游戏循环内部调用世界和玩家 API。

用 `server.NewTestServer` 测试模块时不需要监听网络端口。运行全部 Go 测试：

```sh
go test ./...
```

[Spleef tests](games/spleef/spleef_test.go)

## 许可证

[MIT](LICENSE)
