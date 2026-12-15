# wisp

[English](README.md) | **日本語** | [한국어](README.ko.md) | [简体中文](README.zh-CN.md)

wispは、Goで作ったミニゲームをMinecraft: Java Editionで動かすサーバーです。接続やプレイヤー、チャンク、チャット、コマンドはwispが扱うので、ゲームのルールから書き始められます。

## wispが向いている用途

毎回まっさらなワールドで始められるミニゲームやイベントに向いています。wisp自体はモジュールを持たない空のコアです。遊びのルールはGoのモジュールとしてサーバーに組み込みます。Paperのプラグインを使いたいときは、別のサーバーを選んでください。

## 起動して動くか確かめる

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

ログに`Listening on`と出たら、`localhost:25565`へ接続します。同梱版はモジュールを持たない空のコアなので、モジュールを組み込んで有効にするか自分のゲームを追加するまでワールドは空です（「モジュール、wisp.json、CLI」の節を参照）。止めるときはDockerなら`docker stop wisp`、GoならCtrl+Cです。Goで起動するとすべてのネットワークインターフェースで待ち受けるので、端末内だけで遊ぶなら、上のDockerコマンドを使うか、ファイアウォールで外からの接続を制限してください。

## 接続できる人と再起動後に残る設定

- **直接接続：** 初期設定の`ONLINE_MODE=true`ならMojangアカウントを認証します。`ONLINE_MODE=false`では名前の持ち主を確認しないため、外部から接続できない検証環境に限ります。
- **Velocity経由：** modern forwardingを使い、両側のシークレットをそろえます。`VELOCITY_FORWARDING_SECRET`を設定したサーバーは直接接続を拒否します。
- **再起動後：** wisp自体はワールドを保存しないため、保存するモジュールが無ければワールドも、動作中に変えたホワイトリスト・OP一覧も失われます。同じ一覧を使うなら起動時（または`wisp.json`）に`WHITELIST`と`OPS`を指定します。

## 最初に使う設定とコマンド

設定は`wisp.json`と環境変数から読み込みます（環境変数が優先）。`SERVER_PORT`は標準で`25565`、`MAX_PLAYERS`は`20`です。`MODULES`には組み込んだモジュール名をカンマ区切りで指定します。`MODULES`も`wisp.json`の`modules`も無い場合は既定で有効なモジュールを読み込みます（既定では無し）。

プレイヤーは`/help`、`/list`、`/msg`などを使えます。OPは`/say`、`/kick`、`/stop`なども実行できます。遠隔からコマンドを実行するRCONは`RCON_PASSWORD`を設定するまで無効です。RCON経由ではOP権限で操作できるので、ポートをインターネットへ公開しないでください。

[設定・コマンドの一覧とRCON、Velocityの手順](docs/reference.ja.md)

## モジュール、wisp.json、CLI

作業ディレクトリに`wisp.json`を置くか、`--config <ファイル>`で指定します。ファイルは任意で、書いた値は環境変数で上書きできます。変えたいキーだけを書きます。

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

`modules`を`{}`にするとモジュール無しで起動します。`modules`を書かなければ、`MODULES`が無い限り既定で有効なモジュールを読み込みます（既定では無し）。キーは環境変数のキャメルケース版です（`maxPlayers`、`viewDistance`、`onlineMode`、`whitelist`、`ops`、`rconPort`、`rconPassword`、`logDir`など）。

`wisp`はモジュールとビルドのCLIも兼ねます。

```sh
wisp module add example.com/wisp-mygame
wisp build -o wisp-server         # モジュールを取得して新しい実行ファイルを作る
./wisp-server module enable mygame
./wisp-server module list         # 登録済みモジュールと有効かどうか
./wisp-server module info mygame  # 説明・版・設定項目
./wisp-server module remove example.com/wisp-mygame
```

モジュールはすべてGoのモジュールです。`wisp module add <import path>`で`wisp.json`の`externalModules`にインポートパスを記録し、`wisp build`が`go get`でwispとモジュールを取得し、`github.com/spa77k/wisp/launcher`とモジュールをimportする`main`を生成して`go build`します。Goのモジュールがあるディレクトリ（wispリポジトリのチェックアウトなど）ではそのモジュール内で、それ以外では一時的なGoモジュールでビルドします。組み込んだモジュールは登録された名前で`wisp module enable <名前>`として有効にします。実行時に動的ロードする仕組みはなく、GoプラグインやWASMは読み込みません。Dockerイメージは空のコアの実行ファイルだけなので、Dockerでデータを残すには保存用のモジュールを組み込んだ実行ファイルを使い、ボリュームを付けてください。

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

起動中のサーバーを止めてから実行し、`localhost:25565`へ接続します。石の上から始まれば、モジュールが読み込まれています。

```sh
MODULES=pad go run ./cmd/wisp-pad
```

次のコードは`cmd/wisp-pad/main_test.go`に置きます。ポートを開かず、Minecraftのクライアントを起動せずに初期化を確認できます。`server/`のテストには、ブロックや予約ティック、掘る操作・移動を確かめる例もあります。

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

- **ポートを開けない：** 別のサーバーが起動したままか確認します。Goは`SERVER_PORT=25566 go run ./cmd/wisp`、Dockerは`-p 127.0.0.1:25566:25565`でポートを変更できます。接続先も`25566`に変えます。
- **対応しないバージョンと表示される：** クライアントの起動構成を開き、上に挙げたJava版のバージョンか見ます。それ以外は技術資料のプロトコル変換の項目を読み、実際の組み合わせを試してから招待します。
- **Velocityが要求される、またはログインに失敗する：** 転送を設定した場合はプロキシへ接続します。直接接続の場合はクライアントでMinecraftアカウントにログインし直します。

## ライセンス

[MIT](LICENSE)
