# wisp

[English](README.md) | [日本語](README.ja.md) | [한국어](README.ko.md) | **简体中文**

wisp 是用来运行 Go 小游戏的 Minecraft Java 版服务器。它负责玩家连接、区块、聊天和命令，你可以从玩法规则写起。

## 什么情况下适合用 wisp

如果每局可以从新世界开始，比如自定义竞技场或限时活动，可以把玩法写成 Go 模块，编译到 wisp 中。启用自带的 `worldsave` 和 `blockupdate` 模块，也可以做一个小型持久世界，带简单的水、岩浆、下落方块、作物和红石。如果需要加载 Paper 插件，请使用其他服务端。

## 启动并确认能运行

请使用 Minecraft Java 版 **26.2、26.3 或 26.4**。从仓库根目录运行以下任一组命令。Docker 方式无需在本机安装 Go；直接运行源码需要 Go 1.27 或更新版本。

**用 Docker 启动，仅允许本机访问端口：**

```sh
docker build -t wisp .
docker run -d --name wisp -p 127.0.0.1:25565:25565 wisp
docker logs wisp
```

**用 Go 启动，请在自己管理的设备和网络中运行：**

```sh
go run ./cmd/wisp
```

日志出现 `Listening on` 后，连接 `localhost:25565`。自带程序默认不启用任何模块，所以世界是空的，直到你启用模块或添加自己的游戏。要试用自带模块，可用 `MODULES=worldsave,blockupdate go run ./cmd/wisp` 启动（Docker 中加 `-e MODULES=worldsave,blockupdate`，需要保留世界时再加 `-v wisp-world:/data/world`）。关闭时，Docker 用 `docker stop wisp`，Go 用 Ctrl+C。Go 启动方式会在所有网络接口监听；只在本机试玩时，请使用上面的 Docker 命令，或在防火墙中限制外部连接。

## 谁可以加入，重启后保留什么

- **直接连接：** 保留默认的 `ONLINE_MODE=true`，由 Mojang 验证账号。`ONLINE_MODE=false` 不验证玩家名称，只适合隔离测试。
- **通过 Velocity 连接：** 启用 modern forwarding，并在两端设置相同密钥。配置 `VELOCITY_FORWARDING_SECRET` 后，服务器会拒绝客户端直连。
- **重启后：** 没有保存模块时，世界及运行时修改的白名单、管理员列表不会保存。启用 `worldsave` 后，方块、告示牌、出生点和时间会保存到 `world/world.json.gz`，并在启动时读取；`save-all` 会保存世界。需要每次使用同一份名单时，在启动前（或在 `wisp.json` 中）设置 `WHITELIST` 和 `OPS`。

## 常用设置和命令

设置从 `wisp.json` 和环境变量读取（环境变量优先）。`SERVER_PORT` 默认为 `25565`，`MAX_PLAYERS` 默认为 `20`。`MODULES` 用逗号分隔已编译进服务端的模块名。未设置 `MODULES` 且 `wisp.json` 没有 `modules` 时，加载默认启用的模块（自带程序中没有）。

玩家可使用 `/help`、`/list` 和 `/msg`。管理员还可以使用 `/say`、`/kick` 和 `/stop` 等命令。用于远程执行命令的 RCON 默认关闭，只有设置 `RCON_PASSWORD` 才会启用。RCON 会话拥有管理员权限，不要向公网开放该端口。

[完整的设置与命令，以及 RCON 和 Velocity 的配置说明（英语）](docs/reference.en.md)

## 模块、wisp.json 与 CLI

把 `wisp.json` 放在工作目录，或用 `--config <文件>` 指定。文件可选，写入的值可被环境变量覆盖。只写需要修改的键即可：

```json
{
  "port": 25565,
  "motd": "A Minecraft Server",
  "modules": {
    "worldsave": { "dir": "world", "interval": 6000 },
    "blockupdate": { "water": true, "lava": true, "gravity": true, "crops": true, "redstone": true }
  }
}
```

`modules` 写成 `{}` 表示不加载任何模块；不写 `modules` 且没有 `MODULES` 时加载默认启用的模块（自带程序中没有）。键名是环境变量的驼峰形式（`maxPlayers`、`viewDistance`、`onlineMode`、`whitelist`、`ops`、`rconPort`、`rconPassword`、`logDir` 等）。

`wisp` 同时是模块和构建 CLI：

```sh
wisp module list                  # 已注册模块及是否启用
wisp module info blockupdate      # 说明、版本和设置项
wisp module enable blockupdate    # 修改 wisp.json
wisp module disable worldsave
wisp module add example.com/mymod # 记录外部 Go 模块
wisp module remove example.com/mymod
wisp build -o wisp-server         # 用自带和外部模块重新构建
```

自带模块：

- **`worldsave`**：把方块、告示牌、出生点和时间保存到 `world/world.json.gz`，启动时读取；每隔 `interval`（默认 6000 刻）、执行 `/save-all` 和停止时保存。`/save-off` 暂停自动保存，`/save-on` 恢复；停止时仍会保存。
- **`blockupdate`**：水与岩浆最多流 7/3 格，沙子和沙砾下落，小麦、胡萝卜、马铃薯、甜菜根、下界疣、可可、甜浆果和甘蔗生长，基本红石（线、红石火把、拉杆、按钮、红石灯）可用。启用期间也允许玩家放置和破坏方块。这是简化模型而非原版完整实现：液体只流入空气，没有活塞、比较器、中继器等。

其余模块是 Go 模块。`wisp module add <import path>` 会把导入路径记录到 `wisp.json`；在含 Go 模块的目录（例如 wisp 仓库检出目录）运行 `wisp build`，即可将它与自带模块一起编译成新的可执行文件，然后用注册的名称执行 `wisp module enable <名称>`。模块是编译进去的，不支持运行时加载 Go 插件或 WASM。Docker 中要保留世界，可挂载卷，例如 `-v wisp-world:/data/world`。

## 把第一个 Go 模块编译进服务器

在本仓库创建 `cmd/wisp-pad/main.go`。示例会放一个石头方块，并把出生点设在它正上方。添加玩法时，可以实现 `OnDig` 或 `OnTick` 等回调。操作世界和玩家的 API 应从游戏循环中的回调或命令处理函数调用。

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

先关掉自带的服务器，再运行下面的命令，连接 `localhost:25565`。如果出生在石头上，就说明模块已加载。

```sh
MODULES=pad go run ./cmd/wisp-pad
```

把下面的代码保存为 `cmd/wisp-pad/main_test.go`，不开放端口也能验证初始化。`server/` 的测试还演示了如何模拟方块、挖掘和移动。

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

## 无法启动或加入时怎么检查

- **端口无法绑定：** 检查自带服务器或示例是否仍在运行。Go 可用 `SERVER_PORT=25566 go run ./cmd/wisp`，Docker 可使用 `-p 127.0.0.1:25566:25565`；连接时也用 `25566`。
- **客户端版本不兼容：** 在客户端启动器确认是否使用上面列出的三个 Java 版版本之一。其他版本请参照技术文档中的协议转换说明，测试组合后再邀请玩家。
- **提示需要 Velocity 或无法登录：** 启用了转发就通过代理加入；直接连接时，检查客户端是否已登录 Minecraft 账号。

## 许可证

[MIT](LICENSE)
