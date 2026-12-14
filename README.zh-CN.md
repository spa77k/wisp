# wisp

[English](README.md) | [日本語](README.ja.md) | [한국어](README.ko.md) | **简体中文**

wisp 是用来运行 Go 小游戏的 Minecraft Java 版服务器。它负责玩家连接、区块、聊天和命令，你可以从玩法规则写起。仓库自带可直接运行的 Spleef（雪地挖掘）示例。

## 什么情况下适合用 wisp

如果每局可以从新世界开始，比如自定义竞技场或限时活动，可以把玩法写成 Go 模块，编译到 wisp 中。如果要保存生存世界，或需要加载 Paper 插件，请使用其他服务端。

## 启动 Spleef 并确认能玩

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

日志出现 `Listening on` 后，连接 `localhost:25565`。挖掉脚下的雪并掉下去；如果被传回出生点，Spleef 就已运行。关闭时，Docker 用 `docker stop wisp`，Go 用 Ctrl+C。Go 启动方式会在所有网络接口监听；只在本机试玩时，请使用上面的 Docker 命令，或在防火墙中限制外部连接。

## 谁可以加入，重启后保留什么

- **直接连接：** 保留默认的 `ONLINE_MODE=true`，由 Mojang 验证账号。`ONLINE_MODE=false` 不验证玩家名称，只适合隔离测试。
- **通过 Velocity 连接：** 启用 modern forwarding，并在两端设置相同密钥。配置 `VELOCITY_FORWARDING_SECRET` 后，服务器会拒绝客户端直连。
- **重启后：** 世界及运行时修改的白名单、管理员列表不会保存。`save-all` 仅提供兼容响应，不写入世界数据。需要每次使用同一份名单时，在启动前设置 `WHITELIST` 和 `OPS`。

## 常用设置和命令

在启动前设置环境变量。`SERVER_PORT` 默认为 `25565`，`MAX_PLAYERS` 默认为 `20`。`MODULES` 用逗号分隔已编译进服务端的模块名。不设置则加载所有已注册模块（自带程序只有 Spleef）。

玩家可使用 `/help`、`/list` 和 `/msg`。管理员还可以使用 `/say`、`/kick` 和 `/stop` 等命令。用于远程执行命令的 RCON 默认关闭，只有设置 `RCON_PASSWORD` 才会启用。RCON 会话拥有管理员权限，不要向公网开放该端口。

[完整的设置与命令，以及 RCON 和 Velocity 的配置说明（英语）](docs/reference.en.md)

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

把下面的代码保存为 `cmd/wisp-pad/main_test.go`，不开放端口也能验证初始化。[Spleef 的测试](games/spleef/spleef_test.go)还演示了如何模拟挖掘和移动。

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
