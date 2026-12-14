# wisp

[English](README.md) | **日本語** | [한국어](README.ko.md) | [简体中文](README.zh-CN.md)

wispは、Goで作ったミニゲームをMinecraft: Java Editionで動かすサーバーです。接続やプレイヤー、チャンク、チャット、コマンドはwispが扱うので、ゲームのルールから書き始められます。同梱のSpleefはそのまま動かせます。

## wispが向いている用途

毎回まっさらなワールドで始められるミニゲームやイベントに向いています。遊びのルールはGoのモジュールとしてサーバーに組み込みます。拠点を再起動後も残したいときや、Paperのプラグインを使いたいときは、別のサーバーを選んでください。

## Spleefを起動して遊べるか確かめる

Minecraft: Java Edition **26.2、26.3、26.4**のいずれかを用意し、リポジトリのルートで実行します。Dockerなら手元にGoは不要です。ソースから直接起動するときはGo 1.27以降を使います。

**Dockerで起動する（この端末からのみ接続）：**

```sh
docker build -t wisp .
docker run -d --name wisp -p 127.0.0.1:25565:25565 wisp
docker logs wisp
```

**Goで起動する（管理できる端末・ネットワークで実行）：**

```sh
go run ./cmd/wisp
```

ログに`Listening on`と出たら、`localhost:25565`へ接続します。足元の雪を壊して落ちたあと、スポーン地点へ戻ればSpleefが動いています。止めるときはDockerなら`docker stop wisp`、GoならCtrl+Cです。Goで起動するとすべてのネットワークインターフェースで待ち受けます。端末内だけで遊ぶなら、上のDockerコマンドを使うか、ファイアウォールで外からの接続を制限してください。

## 接続できる人と再起動後に残る設定

- **直接接続：** 初期設定の`ONLINE_MODE=true`ならMojangアカウントを認証します。`ONLINE_MODE=false`では名前の持ち主を確認しないため、外部から接続できない検証環境に限ります。
- **Velocity経由：** modern forwardingを使い、両側のシークレットをそろえます。`VELOCITY_FORWARDING_SECRET`を設定したサーバーは直接接続を拒否します。
- **再起動後：** ワールドと、動作中に変えたホワイトリスト・OP一覧は保存されません。`save-all`には互換性のために応答しますが、ワールドは書き出しません。同じ一覧を使うなら起動時に`WHITELIST`と`OPS`を指定します。

## 最初に使う設定とコマンド

設定は起動前に環境変数で指定します。`SERVER_PORT`は標準で`25565`、`MAX_PLAYERS`は`20`です。`MODULES`には組み込んだモジュール名をカンマ区切りで指定します。空なら登録済みの全モジュール（同梱版ではSpleef）を読み込みます。

プレイヤーは`/help`、`/list`、`/msg`などを使えます。OPは`/say`、`/kick`、`/stop`なども実行できます。遠隔からコマンドを実行するRCONは`RCON_PASSWORD`を設定するまで無効です。RCON経由ではOP権限で操作できるので、ポートをインターネットへ公開しないでください。

[設定・コマンドの一覧とRCON、Velocityの手順](docs/reference.ja.md)

## Goで最初のモジュールを組み込む

このリポジトリに`cmd/wisp-pad/main.go`を作ります。石を1ブロック置き、その真上をスポーン地点にする例です。ゲームの操作を加えるときは`OnDig`や`OnTick`などを実装します。ワールドやプレイヤーを操作するAPIは、ゲームループ上のコールバックやコマンド処理から呼びます。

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

同梱のサーバーを止めてから実行し、`localhost:25565`へ接続します。石の上から始まれば、モジュールが読み込まれています。

```sh
MODULES=pad go run ./cmd/wisp-pad
```

次のコードは`cmd/wisp-pad/main_test.go`に置きます。ポートを開かず、Minecraftのクライアントを起動せずに初期化を確認できます。[Spleefのテスト](games/spleef/spleef_test.go)には、ブロックを掘る操作や移動を確かめる例もあります。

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

## 起動・接続できないとき

- **ポートを開けない：** 同梱版やサンプルが起動したままか確認します。Goは`SERVER_PORT=25566 go run ./cmd/wisp`、Dockerは`-p 127.0.0.1:25566:25565`でポートを変更できます。接続先も`25566`に変えます。
- **対応しないバージョンと表示される：** クライアントの起動構成を開き、上に挙げたJava版のバージョンか見ます。それ以外は技術資料のプロトコル変換の項目を読み、実際の組み合わせを試してから招待します。
- **Velocityが要求される、またはログインに失敗する：** 転送を設定した場合はプロキシへ接続します。直接接続の場合はクライアントでMinecraftアカウントにログインし直します。

## ライセンス

[MIT](LICENSE)
