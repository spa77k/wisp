# wisp

[English](README.md) | [日本語](README.ja.md) | **한국어** | [简体中文](README.zh-CN.md)

wisp는 Go로 직접 만든 미니게임을 실행하는 Minecraft Java Edition 서버입니다. 함께 제공되는 Spleef를 로컬에서 시험한 뒤, 직접 만든 게임을 모듈로 서버에 넣을 수 있습니다.

## 로컬에서 Spleef 실행하기

저장소 루트에서 Docker와 Go 중 하나를 사용하세요. Go로 실행하려면 Go 1.27 이상이 필요합니다. Docker를 사용하면 호스트에 Go를 설치할 필요가 없습니다.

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

로그에 `Listening on …`이 표시되면 Java Edition 26.2, 26.3, 26.4 중 하나로 `localhost:25565`에 접속하세요. 눈 블록을 캐서 발판을 무너뜨려 보세요. 떨어지면 시작 지점으로 돌아갑니다. Docker 서버는 `docker stop wisp`로, Go 프로세스는 Ctrl+C로 중지합니다.

## 월드 저장이 필요한 서버에는 적합하지 않습니다

메모리에서 하나의 오버월드만 실행합니다. 월드 변경 사항, 허용 목록, 운영자 목록은 저장되지 않습니다. 바닐라 생존 서버의 전체 기능이나 Paper 플러그인 로드는 지원하지 않습니다.

직접 접속을 받을 때는 기본 설정인 Mojang 인증을 사용하세요. Velocity 뒤에서 실행할 경우 modern forwarding을 사용하고 양쪽에 같은 포워딩 시크릿을 설정하세요. RCON 포트는 인터넷에 공개하지 마세요.

## 서버 설정 변경하기

서버가 시작되기 전에 환경 변수를 설정하세요. 함께 제공되는 실행 파일은 기본적으로 Spleef를 로드합니다. `MODULES`로 선택할 수 있는 것은 실행 파일에 컴파일된 모듈뿐입니다.

- `SERVER_PORT`: `25565`
- `MAX_PLAYERS`: `20`
- `ONLINE_MODE`: `true`
- `MODULES`: `spleef`

[환경 변수, 명령어, RCON, Velocity 설정 전체 보기(영어)](docs/reference.en.md)

## Go 모듈 작성 및 테스트하기

[Spleef](games/spleef/spleef.go) · [launcher](launcher/launcher.go)

Spleef 코드를 참고하세요. 패키지에서 `server.RegisterModule`을 호출하고, `launcher.Main`을 호출하는 실행 프로그램에서 그 패키지를 가져옵니다. 일부 모듈만 실행하려면 `MODULES`로 선택하세요. 월드와 플레이어 API는 모듈 콜백이나 명령 처리기처럼 서버의 게임 루프에서 호출하세요.

네트워크 포트를 열지 않고 모듈을 시험하려면 `server.NewTestServer`를 사용하세요. Go 테스트 전체를 실행하려면 다음 명령을 사용합니다.

```sh
go test ./...
```

[Spleef tests](games/spleef/spleef_test.go)

## 라이선스

[MIT](LICENSE)
