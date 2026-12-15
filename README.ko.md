# wisp

[English](README.md) | [日本語](README.ja.md) | **한국어** | [简体中文](README.zh-CN.md)

wisp는 Go로 작성한 미니게임을 실행하는 Minecraft: Java Edition 서버입니다. 접속과 플레이어, 청크, 채팅, 명령어는 서버가 처리하므로 게임 규칙부터 작성할 수 있습니다.

## 어떤 서버에 적합한가요?

매번 처음 상태에서 시작해도 되는 미니게임이나 이벤트를 운영할 때 적합합니다. wisp 자체는 모듈이 없는 빈 코어입니다. 별도 저장소의 공식 모듈 [`github.com/spa77k/wisp-modules`](https://github.com/spa77k/wisp-modules)을 쓰면 간단한 물·용암, 떨어지는 블록, 작물, 레드스톤이 있는 작은 영구 월드와 백업도 추가할 수 있습니다. 규칙을 Go 모듈로 작성해서 서버에 포함합니다. Paper 플러그인을 쓰려면 다른 서버를 선택하세요.

## 실행하고 동작 확인하기

Minecraft: Java Edition **26.2, 26.3, 26.4** 중 하나로 접속합니다. 아래 명령은 저장소의 루트에서 실행하세요. Docker를 쓰면 Go를 따로 설치할 필요가 없으며, 소스에서 바로 실행하려면 Go 1.27 이상이 필요합니다.

**Docker: 이 컴퓨터에서만 접속할 수 있게 실행**

```sh
docker build -t wisp .
docker run -d --name wisp -p 127.0.0.1:25565:25565 wisp
docker logs wisp
```

**Go: 직접 관리하는 컴퓨터와 네트워크에서 실행**

```sh
go run ./cmd/wisp
```

로그에 `Listening on`이 나오면 `localhost:25565`로 접속합니다. 기본 실행 파일은 모듈이 없는 빈 코어이므로 모듈을 포함해 켜거나 직접 게임을 추가하기 전까지 월드가 비어 있습니다("모듈, wisp.json, CLI" 절 참고). 종료하려면 Docker는 `docker stop wisp`, Go는 Ctrl+C를 사용합니다. Go 실행기는 모든 네트워크 인터페이스에서 연결을 받으므로 로컬에서만 쓰려면 위의 Docker 명령으로 실행하거나 방화벽에서 외부 접속을 막으세요.

## 접속 인증과 재시작 후 남는 설정

- **직접 접속:** 기본값인 `ONLINE_MODE=true`에서 Mojang 계정을 인증합니다. `ONLINE_MODE=false`는 이름을 인증하지 않으므로 격리된 테스트에만 사용하세요.
- **Velocity 경유:** modern forwarding을 사용하고 양쪽에 같은 비밀 키를 설정합니다. `VELOCITY_FORWARDING_SECRET`을 설정하면 서버가 직접 접속을 거부합니다.
- **재시작:** 저장 모듈이 없으면 월드와 실행 중 바뀐 허용 목록·관리자 목록은 저장되지 않습니다. `worldsave`를 켜면 블록·표지판·스폰 위치·시간이 `world/world.json.gz`에 저장되고 시작할 때 읽어 들입니다. `save-all`로 저장합니다. 매번 같은 목록을 쓸 때는 시작 전(또는 `wisp.json`)에 `WHITELIST`와 `OPS`를 지정하세요.

## 자주 사용하는 설정과 명령어

설정은 `wisp.json`과 환경 변수에서 읽으며 환경 변수가 우선입니다. `SERVER_PORT`의 기본값은 `25565`, `MAX_PLAYERS`는 `20`입니다. `MODULES`에는 서버에 포함한 모듈 이름을 쉼표로 구분해 지정합니다. `MODULES`와 `wisp.json`의 `modules`가 모두 없으면 기본으로 활성화된 모듈을 불러옵니다(기본 실행 파일에는 없음).

플레이어는 `/help`, `/list`, `/msg`를 사용할 수 있습니다. 관리자는 `/say`, `/kick`, `/stop`도 쓸 수 있습니다. 원격 명령 기능인 RCON은 `RCON_PASSWORD`를 지정할 때만 켜집니다. RCON은 관리자 권한으로 실행되므로 포트를 공개 인터넷에 노출하지 마세요.

[전체 설정과 명령어, RCON 및 Velocity 설정(영어)](docs/reference.en.md)

## 모듈, wisp.json, CLI

작업 디렉터리에 `wisp.json`을 두거나 `--config <파일>`로 지정합니다. 파일은 선택이며 적은 값은 환경 변수로 덮어쓸 수 있습니다. 바꿀 키만 적습니다.

```json
{
  "port": 25565,
  "motd": "A Minecraft Server",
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

`modules`를 `{}`로 하면 모듈 없이 실행합니다. `modules`를 적지 않으면 `MODULES`가 없는 한 기본으로 활성화된 모듈을 불러옵니다(기본값은 없음). 키는 환경 변수의 카멜 케이스 형태입니다(`maxPlayers`, `viewDistance`, `onlineMode`, `whitelist`, `ops`, `rconPort`, `rconPassword`, `logDir` 등).

`wisp`는 모듈과 빌드 CLI도 겸합니다.

```sh
wisp module add github.com/spa77k/wisp-modules/worldsave
wisp module add github.com/spa77k/wisp-modules/blockupdate
wisp module add github.com/spa77k/wisp-modules/backup
wisp build -o wisp-server         # 모듈을 받아 새 실행 파일 빌드
./wisp-server module enable worldsave
./wisp-server module enable blockupdate
./wisp-server module enable backup
./wisp-server module list         # 등록된 모듈과 활성화 여부
./wisp-server module info backup  # 설명·버전·설정 항목
./wisp-server module remove github.com/spa77k/wisp-modules/backup
```

공식 모듈(별도 저장소 [`spa77k/wisp-modules`](https://github.com/spa77k/wisp-modules)):

- **`worldsave`**: 블록·표지판·스폰 위치·시간을 `world/world.json.gz`에 저장하고 시작할 때 읽습니다. `interval`(기본 6000틱)마다, `/save-all`, 종료 시 저장합니다. `/save-off`는 자동 저장을 멈추고 `/save-on`은 다시 켜며 종료 시에는 저장합니다.
- **`blockupdate`**: 바닐라식 블록 업데이트. 물과 용암은 흐르고 떨어지고 마르며, 물 생성원·수몰 블록·물과 용암의 반응(흑요석·조약돌·돌)을 처리합니다. 모래·붉은 모래·자갈·suspicious 모래/자갈·콘크리트 파우더·모루가 떨어지고 콘크리트 파우더는 물에서 굳습니다. 작물은 경작지·빛·수분을 고려해 자라며(밀·당근·감자·비트·토치플라워·피처·호박/멜론 줄기·네더 사마귀·카카오·스위트 베리·사탕수수·선인장·대나무·켈프·덩굴 등), 뼛가루·경작지 건조·잎 소멸·풀 번식·얼음 융해·구리 산화·불도 동작합니다. 횃불·표지판·버튼·레버·감압판·문·레일·작물·꽃·묘목 등의 지지 블록 파괴와 울타리·벽·판의 연결 형태도 갱신합니다. 레드스톤은 배선 강도/감쇠/연결, 횃불 반전과 소진, 레버, 버튼, 감압판, 리피터 지연/잠금, 비교기 비교/감산, 관찰자, 램프, 일조 센서, 타깃, 구리 전구, 디스펜서/드로퍼 트리거, 문/트랩도어/울타리 문, TNT 점화를 지원합니다. 피스톤은 밀기/당기기·12블록 제한·점착 블록·밀 수 없는 블록을 처리합니다. 켜져 있는 동안 플레이어의 블록 설치·파괴와 양동이·뼛가루·부싯돌 사용이 가능합니다. 블록 엔티티와 인벤토리, 묘목의 나무 성장, TNT 폭발에 의한 블록 파괴는 아직 지원하지 않습니다.
- **`backup`**: 자동 저장이 켜져 있는 동안 `interval`틱마다 월드 스냅샷을 `<backupDir>/world-<시각>.json.gz`에 저장하고 `keep`개만 남깁니다. 형식은 `worldsave`와 같습니다. 관리자는 `/backup`, `/backup list`, `/rollback [이름]`을 쓸 수 있으며 복원 전에 현재 월드를 `pre-restore`로 자동 백업합니다.

모든 모듈은 Go 모듈입니다. `wisp module add <import path>`로 `wisp.json`의 `externalModules`에 경로를 기록하고, `wisp build`가 `go get`으로 wisp와 모듈을 받아 `github.com/spa77k/wisp/launcher`와 모듈을 import하는 `main`을 생성한 뒤 `go build`합니다. Go 모듈 디렉터리(wisp 저장소 체크아웃 등)에서는 그 모듈 안에서, 그 밖에서는 임시 Go 모듈에서 빌드합니다. 포함한 모듈은 등록된 이름으로 `wisp module enable <이름>`을 실행해 켭니다. 실행 중 동적 로딩은 없으며 Go 플러그인이나 WASM을 읽지 않습니다. Docker 이미지는 빈 코어 실행 파일만 있으므로 Docker에서 월드를 유지하려면 `worldsave`를 포함한 실행 파일을 쓰고 `-v wisp-world:/data/world`처럼 볼륨을 붙이세요.

## 첫 Go 모듈을 서버에 포함하기

이 저장소에 `cmd/wisp-pad/main.go`를 만듭니다. 돌 블록을 한 개 놓고 그 위를 시작 지점으로 삼는 예제입니다. 게임 규칙을 추가하려면 `OnDig`, `OnTick` 같은 콜백을 구현합니다. 월드와 플레이어 API는 게임 루프에서 실행되는 콜백이나 명령 핸들러 안에서 호출하세요.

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

실행 중인 서버를 종료하고 아래 명령을 실행한 후 `localhost:25565`에 접속합니다. 돌 블록 위에서 시작하면 모듈이 로드된 것입니다.

```sh
MODULES=pad go run ./cmd/wisp-pad
```

다음 코드를 `cmd/wisp-pad/main_test.go`에 저장합니다. 서버 포트를 열지 않고도 초기화를 확인할 수 있습니다. `server/`의 테스트에는 블록·예약 틱·블록 부수기·플레이어 이동을 확인하는 예제도 있습니다.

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

## 실행하거나 접속할 수 없을 때

- **포트를 열 수 없음:** 먼저 다른 서버가 아직 실행 중인지 확인합니다. Go는 `SERVER_PORT=25566 go run ./cmd/wisp`, Docker는 `-p 127.0.0.1:25566:25565`로 바꾸고 `25566` 포트로 접속합니다.
- **클라이언트 버전 불일치:** 클라이언트 실행 설정에서 위의 Minecraft Java 에디션 버전 세 가지 중 하나인지 확인합니다. 다른 버전을 쓰려면 기술 문서의 프로토콜 변환 항목을 읽고 접속을 시험한 뒤 플레이어를 초대하세요.
- **Velocity가 필요하다고 나오거나 로그인 실패:** 전달을 설정했다면 프록시로 접속합니다. 직접 접속이라면 클라이언트에서 Minecraft 계정에 로그인되어 있는지 확인합니다.

## 라이선스

[MIT](LICENSE)
