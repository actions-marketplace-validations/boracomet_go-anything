<!-- A short translation of README.md. How it is kept: docs/translations.md -->
# Go Anything

[English](../README.md) · [Türkçe](README_TR.md) · [Deutsch](README_DE.md) · [Español](README_ES.md) · [Français](README_FR.md) · [Português](README_PT.md) · Italiano · [Nederlands](README_NL.md) · [Polski](README_PL.md) · [Русский](README_RU.md) · [Українська](README_UK.md) · [العربية](README_AR.md) · [हिन्दी](README_HI.md) · [日本語](README_JA.md) · [한국어](README_KO.md) · [简体中文](README_ZH.md)

**Porta la tua applicazione in Go e verifica che si comporti ancora allo stesso modo.**

> Questa è una traduzione breve. Il testo completo e aggiornato è il [README](../README.md) in inglese.

## Avvio rapido

Incolla questo nel tuo agente di programmazione:

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

Oppure installalo tu:

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # Go 1.25+, C compiler
go-anything setup
go-anything doctor
```

`setup` lo aggiunge a Claude Code, Codex, Cursor, Gemini CLI, OpenCode e VS Code. `doctor` controlla gli ambienti che servono all'originale. Homebrew, Scoop, `.deb`, `.rpm` e binari: [install](install.md).

> [!WARNING]
> La registrazione esegue il codice reale dell'originale. Lavora su una copia e collega il server a un database di prova.

## Come funziona

1. `go-anything analyze <repo>`: ordina ciò che vale la pena portare.
2. `go-anything bridge <repo> <unit>`: scrive il modulo Go da completare e il wrapper che i chiamanti caricano.
3. `go-anything record <module>`: esegue l'originale e salva ciò che ogni chiamata restituisce, gli errori che solleva e ciò che stampa.
4. `go-anything diff <module>`: ripete ogni caso registrato sul port in Go.
5. `go-anything gate <module>`: decide quando il port è finito: ogni caso coincide, il codice è pulito e nessuna risposta è copiata dalla registrazione.
6. `go-anything enable <module>`: passa i chiamanti a Go; `disable` torna indietro.

`go-anything go --agent "claude" -- <workload>` esegue questi passi in una volta; il port lo scrive il tuo agente.

Si portano anche interi strumenti a riga di comando e server: `app record`, `app front-door`, `app replay`, `app lift`. Laravel passa a Laravel Go e Spring Boot a `net/http`.

Un esito positivo copre i casi eseguiti, non l'intera applicazione.

## Linguaggi supportati

TypeScript/JavaScript, Python, Rust, Ruby, Java, C, C#, PHP, Kotlin, PowerShell, Swift. Che cosa è stato eseguito per ciascuno: [STATUS](STATUS.md).

## Altro

- [Come funziona](how-it-works.md)
- [Comandi](tools.md)
- [Che cosa funziona e che cosa manca](STATUS.md)
- [Guide alla migrazione](skills.md)
- [Modifiche](../CHANGELOG.md)
- [Roadmap](../ROADMAP.md)

## Licenza

[MIT](../LICENSE-MIT). go-anything è un port in Go di [rust-anything](https://github.com/erkamyaman/rust-anything), di Erkam Yaman; vedi [NOTICE](../NOTICE).
