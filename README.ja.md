# wisp

[English](README.md) | **日本語** | [한국어](README.ko.md) | [简体中文](README.zh-CN.md)

wispは、Goで自作ミニゲームを動かすためのMinecraft Java版サーバーです。同梱のSpleefを手元で試してから、自分のゲームをモジュールとして組み込めます。

## 同梱のSpleefを手元で試す

リポジトリのルートで、DockerかGoのどちらかを使います。Goで実行するにはGo 1.27以降が必要です。Dockerを使う場合、手元にGoを入れる必要はありません。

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

ログに `Listening on …` が出たら、Java版の26.2、26.3、26.4のいずれかで `localhost:25565` に接続します。雪を掘って足場を崩し、落ちると開始地点へ戻ります。Dockerは `docker stop wisp`、Goで起動した場合はCtrl+Cで停止できます。

## ワールドを保存するサーバーには向きません

ワールドはメモリ上のオーバーワールド1つです。ワールドの変更、許可リスト、管理者リストは保存されません。バニラのサバイバル機能一式や、Paperのプラグインの読み込みには対応していません。

直接接続では、既定で有効なMojang認証を使ってください。Velocityの背後で動かす場合はmodern forwardingを使い、両側で同じ転送用シークレットを設定します。RCONはインターネットへ公開しないでください。

## 起動時の設定を変える

起動前に環境変数を指定します。同梱の実行ファイルは既定でSpleefを読み込みます。`MODULES` で選べるのは、実行ファイルに組み込んだモジュールです。

- `SERVER_PORT`: `25565`
- `MAX_PLAYERS`: `20`
- `ONLINE_MODE`: `true`
- `MODULES`: `spleef`

[環境変数、コマンド、RCON、Velocityの設定一覧](docs/reference.ja.md)

## Goでモジュールを作ってテストする

[Spleef](games/spleef/spleef.go) · [launcher](launcher/launcher.go)

Spleefのコードから始められます。パッケージ内で `server.RegisterModule` を呼び、`launcher.Main` を実行するプログラムからそのパッケージを読み込みます。一部のモジュールだけ使う場合は `MODULES` で選びます。ワールドやプレイヤーを操作するAPIは、モジュールのコールバックやコマンド処理など、サーバーのゲームループ内から呼び出してください。

ネットワークを開かずにモジュールを確かめるには `server.NewTestServer` を使います。Goのテストをまとめて実行するには、次のコマンドを使います。

```sh
go test ./...
```

[Spleef tests](games/spleef/spleef_test.go)

## ライセンス

[MIT](LICENSE)
