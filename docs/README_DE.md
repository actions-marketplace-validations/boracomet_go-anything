<!-- A short translation of README.md. How it is kept: docs/translations.md -->
# Go Anything

[English](../README.md) · [Türkçe](README_TR.md) · Deutsch · [Español](README_ES.md) · [Français](README_FR.md) · [Português](README_PT.md) · [Italiano](README_IT.md) · [Nederlands](README_NL.md) · [Polski](README_PL.md) · [Русский](README_RU.md) · [Українська](README_UK.md) · [العربية](README_AR.md) · [हिन्दी](README_HI.md) · [日本語](README_JA.md) · [한국어](README_KO.md) · [简体中文](README_ZH.md)

**Bring deine App nach Go und prüfe, dass sie sich weiterhin gleich verhält.**

> Dies ist eine kurze Übersetzung. Vollständig und aktuell ist die englische [README](../README.md).

## Schnellstart

Füge das in deinen Coding-Agenten ein:

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

Oder installiere es selbst:

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # Go 1.25+, C compiler
go-anything setup
go-anything doctor
```

`setup` trägt das Werkzeug in Claude Code, Codex, Cursor, Gemini CLI, OpenCode und VS Code ein. `doctor` prüft die Laufzeiten, die das Original braucht. Homebrew, Scoop, `.deb`, `.rpm` und fertige Programme: [install](install.md).

> [!WARNING]
> Beim Aufzeichnen läuft der echte Code des Originals. Arbeite auf einer Kopie und verbinde einen Server mit einer Testdatenbank.

## So funktioniert es

1. `go-anything analyze <repo>`: ordnet, was sich zu portieren lohnt.
2. `go-anything bridge <repo> <unit>`: schreibt das Go-Modul zum Ausfüllen und den Wrapper, den die Aufrufer laden.
3. `go-anything record <module>`: führt das Original aus und speichert, was jeder Aufruf zurückgibt, als Fehler wirft und ausgibt.
4. `go-anything diff <module>`: spielt jeden aufgezeichneten Fall gegen den Go-Port ab.
5. `go-anything gate <module>`: entscheidet, wann der Port fertig ist: Jeder Fall stimmt überein, der Code ist sauber, und keine Antwort wurde aus der Aufzeichnung kopiert.
6. `go-anything enable <module>`: stellt die Aufrufer auf Go um; `disable` stellt zurück.

`go-anything go --agent "claude" -- <workload>` erledigt diese Schritte in einem Lauf; den Port schreibt dein Coding-Agent.

Auch ganze Kommandozeilenprogramme und Server werden portiert: `app record`, `app front-door`, `app replay`, `app lift`. Laravel wechselt zu Laravel Go, Spring Boot zu `net/http`.

Ein bestandener Lauf deckt die ausgeführten Fälle ab, nicht die ganze App.

## Unterstützte Sprachen

TypeScript/JavaScript, Python, Rust, Ruby, Java, C, C#, PHP, Kotlin, PowerShell, Swift. Was für jede ausgeführt wurde: [STATUS](STATUS.md).

## Mehr

- [So funktioniert es](how-it-works.md)
- [Befehle](tools.md)
- [Was funktioniert, was fehlt](STATUS.md)
- [Migrationsanleitungen](skills.md)
- [Änderungen](../CHANGELOG.md)
- [Roadmap](../ROADMAP.md)

## Lizenz

[MIT](../LICENSE-MIT). go-anything ist ein Go-Port von [rust-anything](https://github.com/erkamyaman/rust-anything) von Erkam Yaman; siehe [NOTICE](../NOTICE).
