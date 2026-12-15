# wisp 技術リファレンス

[README](../README.ja.md) · [English](reference.en.md)

## 以前の計測結果

初回公開時のREADMEには、実行ファイル8.3 MB、`scratch` イメージ14.7 MB、待機時のRSS 9 MB、接続受付まで約40 msと記載されていました。当時同梱していたサンプルモジュールSpleefを読み込んだ、Apple M4（macOS、arm64）でオフラインモードかつ接続者なしの状態での結果です。RSSは起動10秒後、起動時間は5回の中央値です。現行版の測定値や動作要件ではありません。

## 設定

設定は作業ディレクトリの `wisp.json`（または `--config <ファイル>`、環境変数 `WISP_CONFIG`）から読み込み、環境変数で上書きします。ファイルは任意です。キーは下の変数のキャメルケース版です（`SERVER_PORT` は `port`、ほかに `motd`、`maxPlayers`、`maxConnections`、`loginThrottleMs`、`onlineMode`、`sessionServer`、`velocityForwardingSecret`、`viewDistance`、`whitelist`、`ops`、`rconPort`、`rconPassword`、`logDir`）。これに `modules` と `externalModules` が加わります。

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
| `MODULES` | （なし） | 読み込むモジュールをカンマ区切りで。未設定なら既定で有効なモジュールを読み込む（既定では無し） |
| `TZ` | （システム） | ログの時刻のタイムゾーン。タイムゾーンのデータは組み込み済みです |

OP はホワイトリストに載っていなくても、いつでも入れます。

`wisp.json` の `modules` はモジュール名から設定への対応表です。`modules` があればそのモジュールだけを動かし（`{}` なら0個）、無ければ `MODULES`、それも無ければ既定で有効なモジュールを使います（既定では無し）。設定は起動時に検査され、不明なモジュール名・設定名・型の違う値があるとエラーで止まります。

## モジュール、wisp.json、CLI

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

公式モジュール（別リポジトリ [`github.com/spa77k/wisp-modules`](https://github.com/spa77k/wisp-modules)）：

| モジュール | 設定（既定値） | 補足 |
| --- | --- | --- |
| `worldsave` | `dir`（`world`）、`interval`（6000） | ブロック・看板・スポーン地点・時刻を `<dir>/world.json.gz` に保存。起動時に読み込み、自動保存がオンの間は `interval` ティックごと、`/save-all`、停止時に保存する。`interval` が `0` なら定期保存をしない |
| `blockupdate` | `water`・`lava`・`gravity`・`crops`・`redstone`（すべて `true`） | バニラ準拠のブロック更新：水源生成・水没・水と溶岩の反応を含む流体、落下する砂・砂利・コンクリートパウダー・金床、耕地・光・水分・骨粉を考慮する作物、葉の減衰・草の伝播・氷・銅の酸化・火、支持ブロックと接続形状、配線・トーチ・レバー・ボタン・感圧板・リピーター・コンパレーター・オブザーバー・ランプ・日照センサー・ターゲット・銅の電球・ディスペンサー/ドロッパーのトリガー・ドア/トラップドア/フェンスゲート・TNT点火、12ブロック上限と粘着ブロックを持つピストン。プレイヤーはブロック設置・破壊とバケツの使用ができる。ブロックエンティティ/インベントリ、苗木からの木の成長、TNTの爆発によるブロック破壊は未対応 |
| `backup` | `backupDir`（`backups`）、`interval`（6000）、`keep`（10） | 自動保存がオンの間は `interval` ティックごとに、ワールドのスナップショットを `<backupDir>/world-<日時>.json.gz`（`worldsave` と同じ形式）へ書き、`keep` 件だけ残す（`0` で全件）。OP は `/backup`、`/backup list`、`/rollback [名前]` を使える。復元の前に現在のワールドを `pre-restore` としてバックアップする。スナップショットはサーバーのメモリ上のワールドから作る |

`wisp` はCLIも兼ねます。

```sh
wisp [--config wisp.json] run                 # 省略時のコマンド
wisp module list                              # 登録済みモジュールと状態
wisp module info <名前>                       # 版・説明・設定項目
wisp module enable <名前>                     # wisp.jsonで有効化
wisp module disable <名前>                    # wisp.jsonで無効化
wisp module add <名前|import path>            # 登録済みの名前なら有効化、パスなら外部モジュールを追加
wisp module remove <名前|import path>         # モジュールを無効化、または外部パスを削除
wisp build [-o 出力]                          # 既定の出力は wisp-server
```

モジュールはすべてGoのモジュールで、公式のものは [`github.com/spa77k/wisp-modules`](https://github.com/spa77k/wisp-modules)（`worldsave`・`blockupdate`・`backup`）にあります。`wisp module add <import path>` で `wisp.json` の `externalModules` に記録します。`wisp build` は `go get` で wisp とモジュールを取得し、`github.com/spa77k/wisp/launcher` とモジュールを import する `main` を生成して `go build` します。Goのモジュールがあるディレクトリ（wispリポジトリのチェックアウトなど）ではそのモジュール内で、`go.mod` が無いディレクトリでは一時的なGoモジュールでビルドします。できたモジュールは登録名で有効化します。モジュールは実行ファイルに組み込まれ、実行時に Go プラグイン・スクリプト・WASM を読み込む仕組みはありません。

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
| `save-all [flush]`、`save-on`、`save-off` | OP | 返答はバニラと同じ。`save-all` は保存モジュールの `OnSave` を呼び（`flush` はディスクへの書き出しを要求）、`save-on`/`save-off` は自動保存を切り替える。保存モジュールが無ければ何も書かない |
| `stop` | OP | サーバーを止めます |

対象（targets）には、プレイヤー名、`@a`（全員）、`@s`・`@p`（送った人）を指定できます。`minecraft:kick @a` のように `minecraft:` を付けても動きます。コンソールと RCON は OP として扱います。

## RCON

`RCON_PASSWORD` を設定すると RCON が有効になります。RCON から送ったコマンドは `Rcon` という名前の OP として実行され、返答は英語のプレーンテキストで返ります。

Docker イメージには `rcon-cli` が入っています。接続先は環境変数 `RCON_HOST`（既定は `localhost`）、`RCON_PORT`、`RCON_PASSWORD` か、フラグ `--host`、`--port`、`--password` で指定します。引数を付けるとそのコマンドを1つ実行し、付けないと標準入力からコマンドを読みます。

例を実行する前に、手元の環境変数 `RCON_PASSWORD` にパスワードを設定します。ゲーム用のポートは同じ端末からのみ接続でき、RCONのポートは外部に公開しません。

```sh
docker run -d --name wisp -p 127.0.0.1:25565:25565 -e RCON_PASSWORD wisp
docker exec wisp rcon-cli list
# There are 0 of a max of 20 players online:
```

## Velocity との接続

1. `velocity.toml` で `player-info-forwarding-mode = "modern"` にします。
2. Velocity の forwarding secret と同じ値を `VELOCITY_FORWARDING_SECRET` に入れてサーバーを起動します。
3. `velocity.toml` の `[servers]` にサーバーを追加します。

サーバーに直接つないだプレイヤーは「This server requires you to connect with Velocity.」で断られます。アカウントの確認は Velocity が行い、サーバーは Velocity から転送されたプロフィールとIPアドレスを使います。

### Java版のバージョン変換と統合版

wispの対応範囲外のJava版は、Velocity側でバージョン変換が必要です。使うクライアントとプロキシの組み合わせで対応状況を確かめてください。統合版はGeyserとFloodgateの対応情報を確認します。このリポジトリには実機の統合版クライアントで接続を確かめた記録はありません。

## モジュールを書く

モジュールは `server.RegisterModule` で登録します。`wisp module info` と `wisp.json` のために説明や設定項目も持たせるなら `server.RegisterModuleInfo` を使います。

```go
func init() {
	server.RegisterModuleInfo(server.ModuleInfo{
		Name: "mymod", Version: "1.0.0", Description: "何かをする",
		Settings: []server.SettingInfo{{Name: "radius", Default: 8, Description: "効果の範囲"}},
	}, func(st server.Settings) (server.Module, error) {
		return New(st.Int("radius", 8)), nil
	})
}
```

ランチャーは `wisp.json` の設定を `server.Settings` として渡し、モジュールを作る前に不明なキーや型の違う値を拒否します。`server/module.go` と `server/events.go` のハンドラのほかに、`BlockChangeHandler`（どのブロック変更の後にも呼ばれる `OnBlockChange`）、`BlockTickHandler`（`World.ScheduleBlockTick` で予約したティックの `OnBlockTick`）、`WorldRestoreHandler`（`World.Restore` の後の `OnWorldRestore`）、`SaveHandler`（`/save-all` から呼ばれる `OnSave`）を実装できます。`World.Snapshot` と `World.Restore` はブロック・看板・スポーン地点・時刻を `server.WorldSnapshot` として出し入れします。`Server.TickCount` は現在のティック番号、`Server.AutoSave` は `/save-on` が有効かどうかを返します。どれもゲームループ上で動くので、ブロック変更ハンドラでは同じブロックを同期的に変えず、ブロックティックを予約します。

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
