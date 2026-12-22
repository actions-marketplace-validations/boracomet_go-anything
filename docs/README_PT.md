<!-- A short translation of README.md. How it is kept: docs/translations.md -->
# Go Anything

[English](../README.md) · [Türkçe](README_TR.md) · [Deutsch](README_DE.md) · [Español](README_ES.md) · [Français](README_FR.md) · Português · [Italiano](README_IT.md) · [Nederlands](README_NL.md) · [Polski](README_PL.md) · [Русский](README_RU.md) · [Українська](README_UK.md) · [العربية](README_AR.md) · [हिन्दी](README_HI.md) · [日本語](README_JA.md) · [한국어](README_KO.md) · [简体中文](README_ZH.md)

**Migre sua aplicação para Go e confira se ela continua se comportando do mesmo jeito.**

> Esta é uma tradução curta. O texto completo e atual é o [README](../README.md) em inglês.

## Início rápido

Cole isto no seu agente de programação:

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

Ou instale você mesmo:

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # Go 1.25+, C compiler
go-anything setup
go-anything doctor
```

`setup` adiciona a ferramenta ao Claude Code, Codex, Cursor, Gemini CLI, OpenCode e VS Code. `doctor` verifica os ambientes de que o original precisa. Homebrew, Scoop, `.deb`, `.rpm` e binários: [install](install.md).

> [!WARNING]
> A gravação executa o código real do original. Trabalhe em uma cópia e aponte o servidor para um banco de dados de teste.

## Como funciona

1. `go-anything analyze <repo>`: ordena o que vale a pena portar.
2. `go-anything bridge <repo> <unit>`: escreve o módulo Go a preencher e o wrapper que os chamadores carregam.
3. `go-anything record <module>`: executa o original e salva o que cada chamada retorna, lança como erro e imprime.
4. `go-anything diff <module>`: repete cada caso gravado no port em Go.
5. `go-anything gate <module>`: decide quando o port está pronto: todos os casos coincidem, o código está limpo e nenhuma resposta foi copiada da gravação.
6. `go-anything enable <module>`: passa os chamadores para Go; `disable` volta atrás.

`go-anything go --agent "claude" -- <workload>` faz esses passos de uma vez; quem escreve o port é o seu agente.

Ferramentas de linha de comando e servidores inteiros também são portados: `app record`, `app front-door`, `app replay`, `app lift`. Laravel vai para Laravel Go e Spring Boot para `net/http`.

Um resultado aprovado cobre os casos executados, não a aplicação inteira.

## Linguagens suportadas

TypeScript/JavaScript, Python, Rust, Ruby, Java, C, C#, PHP, Kotlin, PowerShell, Swift. O que foi executado para cada uma: [STATUS](STATUS.md).

## Mais

- [Como funciona](how-it-works.md)
- [Comandos](tools.md)
- [O que funciona e o que falta](STATUS.md)
- [Guias de migração](skills.md)
- [Mudanças](../CHANGELOG.md)
- [Roteiro](../ROADMAP.md)

## Licença

[MIT](../LICENSE-MIT). go-anything é um port em Go do [rust-anything](https://github.com/erkamyaman/rust-anything), de Erkam Yaman; veja [NOTICE](../NOTICE).
