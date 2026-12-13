# wisp

[English](README.md) | **日本語**

wispは、Go の標準ライブラリだけで書いた、ごく軽い Minecraft: Java Edition サーバーです。

| | |
|---|---|
| 実行ファイル | 8.3 MB |
| Docker イメージ | 14.7 MB（`FROM scratch`） |
| 待機中のメモリ | 9 MB |
| 起動 | 約 40 ms |

Apple M4（macOS、arm64）で、同梱の `spleef` モジュール、オフラインモード、プレイヤーなしで測りました。実行ファイルは `Dockerfile` と同じ方法でビルドし、メモリは起動から10秒後の常駐メモリ（RSS）、起動はポートが接続を受け付けるまでの時間（5回の中央値）です。

サーバー自体には遊びの中身がありません。ログイン、ワールド、プレイヤー、チャット、コマンド、RCON、ログといった、どのサーバーにも要る部分を受け持ちます。ゲームは **モジュール**（サーバーに組み込んでビルドする Go のパッケージ）として追加します。同梱の `spleef` モジュールは小さな例です。

- 対応するのは Minecraft **26.2・26.3・26.4**（プロトコル 776・777・778）です。接続ごとにクライアントの版を使います
- 単体（オンラインモード・オフラインモード）でも、modern forwarding を使う [Velocity](https://papermc.io/software/velocity) の後ろでも動きます
- RCON の返答がバニラと同じなので、バニラや Paper のサーバー向けに書いたツールをそのまま使えます

## 機能

- **ログイン**: オンラインモード（Mojang の認証と暗号化）、オフラインモード、Velocity の modern forwarding。7秒間の平均で毎秒500を超えるパケットを送ったクライアントは切断されます
- **ワールド**: メモリ上のオーバーワールドが1つ（高さ -64〜319）。空の状態で始まり、保存はしません。モジュールはブロックをステートIDか名前（`stone`、`minecraft:snow_block`）で置きます。各プレイヤーの周りの描画距離内のチャンクを送り、移動に合わせて更新します。チャンクには、ブロックごとのバニラの光の値から計算した空の光とブロックの光を付けます
- **プレイヤー**: プレイヤーどうしの姿と動きが見えます。プレイヤーリストに各プレイヤーのPingが出ます。あるプレイヤーの体を別のプレイヤーから隠す（`HidePlayer`）ことができ、しゃがみ・走り・透明・発光・皮膚の層はほかのプレイヤーに伝わります
- **エンティティ**: モジュールが防具立て、村人、落ちたアイテム、飛ぶもの、花火、落下ブロック、点火したTNT、表示用・インタラクションのエンティティを出せます（種類の番号・メタデータ・装備・テレポート・移動・速度はそのクライアントの版のパケットで送ります）。プレイヤーには描画距離内のエンティティが見え、`ShowOnlyTo`・`HideFrom` で一部のプレイヤーから隠せます。物理を持つエンティティはバニラの重力と空気抵抗で動いてブロックで止まり、近くのプレイヤーが落ちたアイテムを拾い、飛ぶものが当たった相手を `ProjectileHandler` に渡し、TNTは導火線が尽きると爆発します
- **チャット**: 署名なしのチャットを `<名前> メッセージ` の形で全員に送ります。参加・退出のメッセージも出ます。256文字を超えるメッセージ、制御文字、セクション記号（`§`）を送ったプレイヤーは切断されます。連投もバニラと同じく切断の対象です
- **アイテムとメニュー**: 版ごとのデータコンポーネント（カスタム名・説明文・エンチャント・ポーション・プレイヤーの頭・食べ物など）を持つアイテム、手持ちと防具を含むインベントリ、チェストのようなメニューがあります。メニューは、クリックを知らせるだけで中身を変えないものと、バニラと同じ操作（シフトクリック・数字キー・ドラッグ・捨てる）でプレイヤーが物を出し入れできる収納のものがあります。同じメニューを複数人が開くと、中身は全員で共有されます
- **コマンド**: バニラと同じ返答をする組み込みコマンドと、モジュールが登録するコマンド。クライアントにはコマンドツリーを送るので、クライアント側でもコマンドとして認識されます
- **RCON**: Docker イメージに `rcon-cli` を同梱しています
- **ログ**: 標準出力に出し、`latest.log` にも書きます。Paper と同じく、起動時と日付が変わったときに前の `latest.log` を `<日付>-<番号>.log.gz` として保存します
- **停止**: SIGINT か SIGTERM を受けると、プレイヤーを「Server closed」で切断してから終了します
- **コンソール**: 標準入力に打ったコマンドをコンソールとして実行します

### 制限

- 26.2 より古い、26.4 より新しいクライアントは、プロキシに ViaVersion を入れて接続します（[Velocity との接続](#velocity-との接続)を参照）
- ワールド、ホワイトリスト、OP の一覧は、どれも保存しません。ホワイトリストは起動中にオン・オフを切り替えることしかできません
- ダメージはありません
- パケットの圧縮はしません
- ワールドは1つだけです

## すぐに試す

Docker でビルドして起動します。

```sh
docker build -t wisp .
docker run -d --name wisp -p 25565:25565 -e ONLINE_MODE=false wisp
```

26.2・26.3・26.4 のクライアントで `localhost` に接続します。`ONLINE_MODE=false` ではだれでも好きな名前で入れます。外すと Mojang でアカウントを確かめます。

Go で直接動かすこともできます。

```sh
ONLINE_MODE=false go run ./cmd/wisp
```

準備ができると `Listening on ...` とログに出ます。

## 設定

設定は環境変数で渡します。

| 変数 | 既定値 | 意味 |
| --- | --- | --- |
| `SERVER_PORT` | `25565` | ゲームのポート |
| `MOTD` | `A Minecraft Server` | サーバー一覧に出る説明 |
| `MAX_PLAYERS` | `20` | 同時に入れるプレイヤー数 |
| `MAX_CONNECTIONS` | `MAX_PLAYERS` + 50 | 同時に開ける接続数。サーバー一覧の問い合わせと、ログイン途中の接続も含みます |
| `LOGIN_THROTTLE_MS` | `1000` | 同じIPからのログインの最短間隔。`0` で無効。Velocity の後ろでは使いません |
| `ONLINE_MODE` | `true` | `false` で Mojang の認証を切ります |
| `SESSION_SERVER` | Mojang のもの | オンラインモードで使うセッションサーバー |
| `VELOCITY_FORWARDING_SECRET` | （空） | 設定すると、Velocity から転送されたプレイヤーだけが入れます |
| `VIEW_DISTANCE` | `8` | 描画距離（チャンク数、最大32） |
| `WHITELIST` | （空） | 名前かUUIDをカンマ区切りで。設定すると、起動時からホワイトリストがオンになります |
| `OPS` | （空） | OP にする名前かUUIDをカンマ区切りで |
| `RCON_PORT` | `25575` | RCON のポート |
| `RCON_PASSWORD` | （空） | 空の間は RCON が無効です |
| `LOG_DIR` | `logs` | ログのディレクトリ（Docker イメージでは `/data/logs`） |
| `MODULES` | `spleef` | 読み込むモジュールをカンマ区切りで |
| `TZ` | （システム） | ログの時刻のタイムゾーン。タイムゾーンのデータは組み込み済みです |

OP はホワイトリストに載っていなくても、いつでも入れます。

## コマンド

| コマンド | 使える人 | 補足 |
| --- | --- | --- |
| `help`、`?` | 全員 | 送った人が使えるコマンドの一覧 |
| `list` | 全員 | `There are N of a max of M players online: ...` |
| `msg`、`tell`、`w` `<player> <message>` | 全員 | 個人メッセージ |
| `say <message>` | OP | `[送った人] メッセージ` を全員に送ります |
| `tellraw <targets> <json>` | OP | JSON のテキストコンポーネントを送ります |
| `kick <targets> [reason]` | OP | |
| `gamemode <mode> [targets]` | OP | `survival`、`creative`、`adventure`、`spectator`、または `0`〜`3` |
| `tp`、`teleport` | OP | `<x> <y> <z>`、`<player>`、`<targets> <x> <y> <z>`、`<targets> <player>`。`~` は相対座標 |
| `whitelist on\|off\|list` | OP | |
| `tps` | OP | 1分・5分・15分の平均。Paper と同じ方法で測ります |
| `save-all [flush]`、`save-on`、`save-off` | OP | 返答はバニラと同じですが、ディスクには何も書きません |
| `stop` | OP | サーバーを止めます |

対象（targets）には、プレイヤー名、`@a`（全員）、`@s`・`@p`（送った人）を指定できます。`minecraft:kick @a` のように `minecraft:` を付けても動きます。コンソールと RCON は OP として扱います。

## RCON

`RCON_PASSWORD` を設定すると RCON が有効になります。RCON から送ったコマンドは `Rcon` という名前の OP として実行され、返答は英語のプレーンテキストで返ります。

Docker イメージには `rcon-cli` が入っています。接続先は環境変数 `RCON_HOST`（既定は `localhost`）、`RCON_PORT`、`RCON_PASSWORD` か、フラグ `--host`、`--port`、`--password` で指定します。引数を付けるとそのコマンドを1つ実行し、付けないと標準入力からコマンドを読みます。

```sh
docker run -d --name wisp -p 25565:25565 -e RCON_PASSWORD=change-me wisp
docker exec wisp rcon-cli list
# There are 0 of a max of 20 players online:
```

## Velocity との接続

1. `velocity.toml` で `player-info-forwarding-mode = "modern"` にします。
2. Velocity の forwarding secret と同じ値を `VELOCITY_FORWARDING_SECRET` に入れてサーバーを起動します。
3. `velocity.toml` の `[servers]` にサーバーを追加します。

サーバーに直接つないだプレイヤーは「This server requires you to connect with Velocity.」で断られます。アカウントの確認は Velocity が行い、サーバーは Velocity から転送されたプロフィールとIPアドレスを使います。

### 古い・新しいクライアントと統合版のプレイヤー（Geyser）

サーバーが話せるのは 26.2 から 26.4 までです。Velocity に [ViaVersion](https://viaversion.com/) を入れると、古い・新しい Java 版クライアントも入れます。

統合版（Bedrock）のプレイヤーを入れるには、Velocity に Geyser と Floodgate を入れます。Geyser は最新の Java 版として接続するので、それが 26.4 より新しいときはこちらも Velocity に ViaVersion が要ります。統合版のプレイヤーは Floodgate の UUID と名前で入ってきます。

実際の統合版クライアントでは試していません。

## モジュールの書き方

モジュールは、`Name` メソッドを持つ型なら何でもかまいません。サーバーは、次の任意のインターフェースを通してモジュールを呼びます。

| インターフェース | 呼ばれるとき |
| --- | --- |
| `Initializer` | サーバーが接続を受け付ける前に1回。ワールドを作り、コマンドを登録するのはここです |
| `JoinHandler` | プレイヤーがスポーンした後 |
| `QuitHandler` | プレイヤーが抜けた後 |
| `MoveHandler` | プレイヤーが移動したり向きを変えたりした後。ハンドラーがプレイヤーをテレポートさせると、その移動は後に続くモジュールにもほかのプレイヤーにも伝わりません |
| `DigHandler` | プレイヤーがブロックを壊し始めたとき、やめたとき、壊し終えたとき。ブロックは、ハンドラーが変えたときだけ変わります |
| `ChatHandler` | チャットを全員に送る前。`true` を返すと送りません |
| `TickHandler` | 1ティックごと（1秒に20回） |
| `StopHandler` | サーバーが止まるとき |

コールバックはすべて、ゲームループの1つの goroutine の上で動きます。`Server`、`World`、`Player` のメソッドも、必ずその goroutine から（コールバックかコマンドの `Run` の中で）呼びます。

次は同梱の `spleef` モジュールを短くしたものです。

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

モジュールを使えるようにするには、`cmd/wisp/main.go` の `modules` マップに追加し、`MODULES` にその名前を書きます。

```go
var modules = map[string]func() server.Module{
	"spleef": func() server.Module { return spleef.New() },
}
```

モジュールは `Server.RegisterCommand` でコマンドを追加できます。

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

メッセージは `Component` の値です。`server.Text` はそのままの文字列を、`server.Translate` は各クライアントがそれぞれの言語で表示する翻訳メッセージを作ります。

### モジュールのテスト

`server.NewTestServer` は、ネットワークもゲームループも使わずにサーバーを動かします。各メソッドが1つのイベントをその場で処理します。

```go
ts, _ := server.NewTestServer(server.Config{}, spleef.New())
p := ts.Join("Alex")
ts.Dig(p, 0, 64, 0, server.DigStarted)
ts.Move(p, 3, 39, 4)
ts.Tick(2400)
msgs := ts.Messages(p) // chat the player received, as plain text
```

ほかに `Quit`、`Chat`、`Command`、`Console` があります。テストの全体は `games/spleef/spleef_test.go` にあります。

## 開発

```sh
go test ./...
```

パケット番号（`server/packets_gen.go`）とブロックの表は、26.2・26.3・26.4 のバニラのデータ生成が出す
`generated/reports/packets.json` と `blocks.json` から生成しています。

```sh
node tools/genpackets.js <参照先のディレクトリ>       # server/packets_gen.go
node tools/genids.js <参照先のディレクトリ>           # server/ids_<版>.txt.gz（静的レジストリの番号）
node tools/genblocks.js <26.4 の blocks.json>          # server/blocks.tsv
node tools/genblockmaps.js <26.4 の blocks.json> <26.2 の blocks.json> <26.3 の blocks.json>
node tools/genitemmeta.js <item.json>                  # server/itemstack.tsv（64 個ずつ積めないアイテム）
```

`server/blocklight.bin`（ブロックの状態ごとの、出す光の強さと光を弱める量）は
`tools/genlight/GenLight.java` で書き出します。bundler から取り出した 26.4 のサーバー jar
（`META-INF/versions/26.4/server-26.4.jar` と `META-INF/libraries` の下の jar）を読み込むので、
bundler を展開したディレクトリで実行します。

```sh
java -cp "META-INF/versions/26.4/server-26.4.jar:$(find META-INF/libraries -name '*.jar' | tr '\n' :)" <repo>/tools/genlight/GenLight.java <repo>/server/blocklight.bin
```

`server/itemstack.tsv` は Minestom が使うアイテムのデータから作っています。そのデータは
Minestom の生成器がバニラサーバーから取ったもので、版に合う `net.minestom:data` の jar
（26.4 なら 26.4-rv1）の `net/minestom/data/item.json` にあります。

レジストリのデータ（`server/registry_26.*_full.bin` と `_names.bin`）は、各版のバニラサーバーに
`tools/captureregistry` で接続して保存しています。known packs に `minecraft:core` を返す場合と
返さない場合の2回取ります。

```sh
go run ./tools/captureregistry -addr 127.0.0.1:25565 -version 26.4 -protocol 778 -known
go run ./tools/captureregistry -addr 127.0.0.1:25565 -version 26.4 -protocol 778 -known=false
```

`check/viaproxy.js` は mineflayer の確認を ViaProxy 越しに 26.2 と 26.3 で行います
（ViaProxy はまだ 26.4 を知らないので、26.4 は `go test ./...` のログインとパケットのテストで確かめます）。
`check/inventory/viaproxy.js` は同じことをアイテムとメニューについて行います。確認用のモジュールは
`check/inventorycheck` にあり、`SERVER_PORT=25584 go run ./check/inventorycheck/cmd/wisp-inventory-check`
で起動したサーバーにつなぎます。

`check/entity/viaproxy.js` は同じことをエンティティで行います。先に
`SERVER_PORT=25583 go run ./check/entity` で確認用のサーバーを起動しておき、防具立て・落ちた
アイテム・表示用・インタラクションのエンティティが見えること、TNT が爆発すること、エンダー
パールが壁に当たること、エンティティへの攻撃と右クリックが届くこと、隠したプレイヤーが
見えないことを確かめます。

## ライセンス

MIT（[LICENSE](LICENSE)）。
