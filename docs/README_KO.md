<!-- A short translation of README.md. How it is kept: docs/translations.md -->
# Go Anything

[English](../README.md) · [Türkçe](README_TR.md) · [Deutsch](README_DE.md) · [Español](README_ES.md) · [Français](README_FR.md) · [Português](README_PT.md) · [Italiano](README_IT.md) · [Nederlands](README_NL.md) · [Polski](README_PL.md) · [Русский](README_RU.md) · [Українська](README_UK.md) · [العربية](README_AR.md) · [हिन्दी](README_HI.md) · [日本語](README_JA.md) · 한국어 · [简体中文](README_ZH.md)

**앱을 Go로 옮기고, 여전히 똑같이 동작하는지 확인하세요.**

> 짧은 번역입니다. 전체 최신 내용은 영어 [README](../README.md)에 있습니다.

## 빠른 시작

코딩 에이전트에 다음을 붙여 넣으세요:

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

또는 직접 설치하세요:

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # Go 1.25+, C compiler
go-anything setup
go-anything doctor
```

`setup`은 Claude Code, Codex, Cursor, Gemini CLI, OpenCode, VS Code에 도구를 추가합니다. `doctor`는 원본에 필요한 실행 환경을 확인합니다. Homebrew, Scoop, `.deb`, `.rpm`, 바이너리: [install](install.md)

> [!WARNING]
> 기록할 때 원본의 실제 코드가 실행됩니다. 복사본에서 작업하고 서버는 테스트 데이터베이스에 연결하세요.

## 작동 방식

1. `go-anything analyze <repo>`: 옮길 가치가 있는 것을 순위로 보여 줍니다.
2. `go-anything bridge <repo> <unit>`: 채워 넣을 Go 모듈과 호출하는 쪽이 불러올 래퍼를 만듭니다.
3. `go-anything record <module>`: 원본을 실행해 각 호출의 반환값, 오류, 출력을 저장합니다.
4. `go-anything diff <module>`: 기록한 모든 사례를 Go 포트에서 다시 실행합니다.
5. `go-anything gate <module>`: 포트가 끝났는지 판단합니다. 모든 사례가 일치하고, 코드가 깨끗하며, 기록에서 답을 베끼지 않아야 합니다.
6. `go-anything enable <module>`: 호출하는 쪽을 Go로 전환합니다. `disable`로 되돌립니다.

`go-anything go --agent "claude" -- <workload>`는 이 단계를 한 번에 실행하고, 포트는 에이전트가 작성합니다.

명령줄 도구와 서버 전체도 옮길 수 있습니다: `app record`, `app front-door`, `app replay`, `app lift`. Laravel은 Laravel Go로, Spring Boot는 `net/http`로 옮깁니다.

통과는 실행한 사례만 보장하며 앱 전체를 보장하지 않습니다.

## 지원 언어

TypeScript/JavaScript, Python, Rust, Ruby, Java, C, C#, PHP, Kotlin, PowerShell, Swift. 언어마다 실행한 내용: [STATUS](STATUS.md)

## 더 보기

- [작동 방식](how-it-works.md)
- [명령어](tools.md)
- [되는 것과 빠진 것](STATUS.md)
- [마이그레이션 가이드](skills.md)
- [변경 사항](../CHANGELOG.md)
- [로드맵](../ROADMAP.md)

## 라이선스

[MIT](../LICENSE-MIT). go-anything은 Erkam Yaman의 [rust-anything](https://github.com/erkamyaman/rust-anything)를 Go로 옮긴 것입니다. [NOTICE](../NOTICE)를 참고하세요.
