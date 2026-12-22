<!-- A short translation of README.md. How it is kept: docs/translations.md -->
# Go Anything

[English](../README.md) · [Türkçe](README_TR.md) · [Deutsch](README_DE.md) · [Español](README_ES.md) · [Français](README_FR.md) · [Português](README_PT.md) · [Italiano](README_IT.md) · [Nederlands](README_NL.md) · Polski · [Русский](README_RU.md) · [Українська](README_UK.md) · [العربية](README_AR.md) · [हिन्दी](README_HI.md) · [日本語](README_JA.md) · [한국어](README_KO.md) · [简体中文](README_ZH.md)

**Przenieś aplikację do Go i sprawdź, że nadal działa tak samo.**

> To krótkie tłumaczenie. Pełny i aktualny tekst to angielski [README](../README.md).

## Szybki start

Wklej to do swojego agenta programistycznego:

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

Albo zainstaluj samodzielnie:

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # Go 1.25+, C compiler
go-anything setup
go-anything doctor
```

`setup` dodaje narzędzie do Claude Code, Codex, Cursor, Gemini CLI, OpenCode i VS Code. `doctor` sprawdza środowiska, których potrzebuje oryginał. Homebrew, Scoop, `.deb`, `.rpm` i gotowe pliki: [install](install.md).

> [!WARNING]
> Nagrywanie uruchamia prawdziwy kod oryginału. Pracuj na kopii i podłącz serwer do testowej bazy danych.

## Jak to działa

1. `go-anything analyze <repo>`: układa według tego, co warto przenieść.
2. `go-anything bridge <repo> <unit>`: tworzy moduł Go do uzupełnienia i wrapper ładowany przez wywołujących.
3. `go-anything record <module>`: uruchamia oryginał i zapisuje, co każde wywołanie zwraca, jaki zgłasza błąd i co wypisuje.
4. `go-anything diff <module>`: odtwarza każdy nagrany przypadek na porcie w Go.
5. `go-anything gate <module>`: decyduje, kiedy port jest gotowy: każdy przypadek się zgadza, kod jest czysty, a żadna odpowiedź nie została skopiowana z nagrania.
6. `go-anything enable <module>`: przełącza wywołujących na Go; `disable` cofa zmianę.

`go-anything go --agent "claude" -- <workload>` wykonuje te kroki za jednym razem; port pisze twój agent.

Można też przenieść całe narzędzia wiersza poleceń i serwery: `app record`, `app front-door`, `app replay`, `app lift`. Laravel przechodzi na Laravel Go, a Spring Boot na `net/http`.

Zaliczony wynik obejmuje uruchomione przypadki, a nie całą aplikację.

## Obsługiwane języki

TypeScript/JavaScript, Python, Rust, Ruby, Java, C, C#, PHP, Kotlin, PowerShell, Swift. Co uruchomiono dla każdego z nich: [STATUS](STATUS.md).

## Więcej

- [Jak to działa](how-it-works.md)
- [Polecenia](tools.md)
- [Co działa, a czego brakuje](STATUS.md)
- [Przewodniki migracji](skills.md)
- [Zmiany](../CHANGELOG.md)
- [Plan rozwoju](../ROADMAP.md)

## Licencja

[MIT](../LICENSE-MIT). go-anything to port w Go projektu [rust-anything](https://github.com/erkamyaman/rust-anything) autorstwa Erkama Yamana; zobacz [NOTICE](../NOTICE).
