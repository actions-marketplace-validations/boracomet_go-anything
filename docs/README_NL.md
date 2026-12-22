<!-- A short translation of README.md. How it is kept: docs/translations.md -->
# Go Anything

[English](../README.md) · [Türkçe](README_TR.md) · [Deutsch](README_DE.md) · [Español](README_ES.md) · [Français](README_FR.md) · [Português](README_PT.md) · [Italiano](README_IT.md) · Nederlands · [Polski](README_PL.md) · [Русский](README_RU.md) · [Українська](README_UK.md) · [العربية](README_AR.md) · [हिन्दी](README_HI.md) · [日本語](README_JA.md) · [한국어](README_KO.md) · [简体中文](README_ZH.md)

**Zet je app over naar Go en controleer dat hij zich nog hetzelfde gedraagt.**

> Dit is een korte vertaling. De volledige en actuele tekst is de Engelse [README](../README.md).

## Snel beginnen

Plak dit in je codeeragent:

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

Of installeer het zelf:

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # Go 1.25+, C compiler
go-anything setup
go-anything doctor
```

`setup` voegt het toe aan Claude Code, Codex, Cursor, Gemini CLI, OpenCode en VS Code. `doctor` controleert de omgevingen die het origineel nodig heeft. Homebrew, Scoop, `.deb`, `.rpm` en losse programma's: [install](install.md).

> [!WARNING]
> Opnemen voert de echte code van het origineel uit. Werk op een kopie en koppel een server aan een testdatabase.

## Hoe het werkt

1. `go-anything analyze <repo>`: rangschikt wat het porten waard is.
2. `go-anything bridge <repo> <unit>`: schrijft de Go-module om in te vullen en de wrapper die de aanroepers laden.
3. `go-anything record <module>`: voert het origineel uit en bewaart wat elke aanroep teruggeeft, als fout gooit en afdrukt.
4. `go-anything diff <module>`: speelt elk opgenomen geval af tegen de Go-port.
5. `go-anything gate <module>`: bepaalt wanneer de port klaar is: elk geval klopt, de code is schoon en geen antwoord is uit de opname gekopieerd.
6. `go-anything enable <module>`: zet de aanroepers over op Go; `disable` zet ze terug.

`go-anything go --agent "claude" -- <workload>` doet deze stappen in één keer; je agent schrijft de port.

Hele opdrachtregelprogramma's en servers kunnen ook over: `app record`, `app front-door`, `app replay`, `app lift`. Laravel gaat naar Laravel Go en Spring Boot naar `net/http`.

Een geslaagde controle dekt de uitgevoerde gevallen, niet de hele app.

## Ondersteunde talen

TypeScript/JavaScript, Python, Rust, Ruby, Java, C, C#, PHP, Kotlin, PowerShell, Swift. Wat voor elke taal is uitgevoerd: [STATUS](STATUS.md).

## Meer

- [Hoe het werkt](how-it-works.md)
- [Opdrachten](tools.md)
- [Wat werkt en wat ontbreekt](STATUS.md)
- [Migratiegidsen](skills.md)
- [Wijzigingen](../CHANGELOG.md)
- [Routekaart](../ROADMAP.md)

## Licentie

[MIT](../LICENSE-MIT). go-anything is een Go-port van [rust-anything](https://github.com/erkamyaman/rust-anything) van Erkam Yaman; zie [NOTICE](../NOTICE).
