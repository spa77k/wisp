# wisp

[English](README.md) | [日本語](README.ja.md) | **한국어** | [简体中文](README.zh-CN.md)

wisp는 Go로 작성한 미니게임을 실행하는 Minecraft: Java Edition 서버입니다. 접속과 플레이어, 청크, 채팅, 명령어는 서버가 처리하므로 게임 규칙부터 작성할 수 있습니다. 함께 제공되는 스플리프(Spleef)는 바로 플레이할 수 있는 예제입니다.

## 어떤 서버에 적합한가요?

매번 처음 상태에서 시작해도 되는 미니게임이나 이벤트를 운영할 때 적합합니다. 규칙을 Go 모듈로 작성해서 서버에 포함합니다. 월드를 재시작 이후에도 유지하거나 Paper 플러그인을 쓰려면 다른 서버를 선택하세요.

## 스플리프를 실행하고 확인하기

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

로그에 `Listening on`이 나오면 `localhost:25565`로 접속합니다. 발밑의 눈을 부수고 떨어졌을 때 시작 지점으로 돌아오면 스플리프가 동작한 것입니다. 종료하려면 Docker는 `docker stop wisp`, Go는 Ctrl+C를 사용합니다. Go 실행기는 모든 네트워크 인터페이스에서 연결을 받습니다. 로컬에서만 쓰려면 위의 Docker 명령으로 실행하거나 방화벽에서 외부 접속을 막으세요.

## 접속 인증과 재시작 후 남는 설정

- **직접 접속:** 기본값인 `ONLINE_MODE=true`에서 Mojang 계정을 인증합니다. `ONLINE_MODE=false`는 이름을 인증하지 않으므로 격리된 테스트에만 사용하세요.
- **Velocity 경유:** modern forwarding을 사용하고 양쪽에 같은 비밀 키를 설정합니다. `VELOCITY_FORWARDING_SECRET`을 설정하면 서버가 직접 접속을 거부합니다.
- **재시작:** 월드와 실행 중 바뀐 허용 목록·관리자 목록은 저장되지 않습니다. `save-all`은 호환성을 위한 응답만 반환하고 월드 파일을 쓰지 않습니다. 매번 같은 목록을 쓸 때는 시작 전에 `WHITELIST`와 `OPS`를 지정하세요.

## 자주 사용하는 설정과 명령어

환경 변수는 서버를 실행하기 전에 설정합니다. `SERVER_PORT`의 기본값은 `25565`, `MAX_PLAYERS`는 `20`입니다. `MODULES`에는 서버에 포함한 모듈 이름을 쉼표로 구분해 지정합니다. 비워 두면 등록된 모듈을 모두 불러옵니다(기본 실행 파일에서는 스플리프).

플레이어는 `/help`, `/list`, `/msg`를 사용할 수 있습니다. 관리자는 `/say`, `/kick`, `/stop`도 쓸 수 있습니다. 원격 명령 기능인 RCON은 `RCON_PASSWORD`를 지정할 때만 켜집니다. RCON은 관리자 권한으로 실행되므로 포트를 공개 인터넷에 노출하지 마세요.

[전체 설정과 명령어, RCON 및 Velocity 설정(영어)](docs/reference.en.md)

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

기본 서버를 종료하고 아래 명령을 실행한 후 `localhost:25565`에 접속합니다. 돌 블록 위에서 시작하면 모듈이 로드된 것입니다.

```sh
MODULES=pad go run ./cmd/wisp-pad
```

다음 코드를 `cmd/wisp-pad/main_test.go`에 저장합니다. 서버 포트를 열지 않고도 초기화를 확인할 수 있습니다. [스플리프 테스트](games/spleef/spleef_test.go)에는 블록을 부수거나 플레이어를 움직이는 예제도 있습니다.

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

- **포트를 열 수 없음:** 먼저 기본 서버나 예제 서버가 아직 실행 중인지 확인합니다. Go는 `SERVER_PORT=25566 go run ./cmd/wisp`, Docker는 `-p 127.0.0.1:25566:25565`로 바꾸고 `25566` 포트로 접속합니다.
- **클라이언트 버전 불일치:** 클라이언트 실행 설정에서 위의 Minecraft Java 에디션 버전 세 가지 중 하나인지 확인합니다. 다른 버전을 쓰려면 기술 문서의 프로토콜 변환 항목을 읽고 접속을 시험한 뒤 플레이어를 초대하세요.
- **Velocity가 필요하다고 나오거나 로그인 실패:** 전달을 설정했다면 프록시로 접속합니다. 직접 접속이라면 클라이언트에서 Minecraft 계정에 로그인되어 있는지 확인합니다.

## 라이선스

[MIT](LICENSE)
