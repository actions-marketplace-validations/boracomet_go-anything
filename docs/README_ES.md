<!-- A short translation of README.md. How it is kept: docs/translations.md -->
# Go Anything

[English](../README.md) · [Türkçe](README_TR.md) · [Deutsch](README_DE.md) · Español · [Français](README_FR.md) · [Português](README_PT.md) · [Italiano](README_IT.md) · [Nederlands](README_NL.md) · [Polski](README_PL.md) · [Русский](README_RU.md) · [Українська](README_UK.md) · [العربية](README_AR.md) · [हिन्दी](README_HI.md) · [日本語](README_JA.md) · [한국어](README_KO.md) · [简体中文](README_ZH.md)

**Migra tu aplicación a Go y comprueba que se sigue comportando igual.**

> Esta es una traducción breve. El texto completo y actual es el [README](../README.md) en inglés.

## Inicio rápido

Pega esto en tu agente de programación:

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

O instálalo tú:

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # Go 1.25+, C compiler
go-anything setup
go-anything doctor
```

`setup` lo añade a Claude Code, Codex, Cursor, Gemini CLI, OpenCode y VS Code. `doctor` comprueba los entornos que necesita el original. Homebrew, Scoop, `.deb`, `.rpm` y binarios: [install](install.md).

> [!WARNING]
> La grabación ejecuta el código real del original. Trabaja sobre una copia y conecta el servidor a una base de datos de pruebas.

## Cómo funciona

1. `go-anything analyze <repo>`: ordena lo que merece la pena portar.
2. `go-anything bridge <repo> <unit>`: escribe el módulo de Go por completar y el envoltorio que cargan quienes lo llaman.
3. `go-anything record <module>`: ejecuta el original y guarda lo que cada llamada devuelve, los errores que lanza y lo que imprime.
4. `go-anything diff <module>`: repite cada caso grabado contra el port en Go.
5. `go-anything gate <module>`: decide cuándo está terminado el port: todos los casos coinciden, el código está limpio y ninguna respuesta se copió de la grabación.
6. `go-anything enable <module>`: pasa las llamadas a Go; `disable` vuelve atrás.

`go-anything go --agent "claude" -- <workload>` hace estos pasos de una vez; el port lo escribe tu agente.

También se portan herramientas de línea de comandos y servidores enteros: `app record`, `app front-door`, `app replay`, `app lift`. Laravel pasa a Laravel Go y Spring Boot a `net/http`.

Un resultado correcto cubre los casos ejecutados, no toda la aplicación.

## Lenguajes admitidos

TypeScript/JavaScript, Python, Rust, Ruby, Java, C, C#, PHP, Kotlin, PowerShell, Swift. Qué se ha ejecutado para cada uno: [STATUS](STATUS.md).

## Más

- [Cómo funciona](how-it-works.md)
- [Comandos](tools.md)
- [Qué funciona y qué falta](STATUS.md)
- [Guías de migración](skills.md)
- [Cambios](../CHANGELOG.md)
- [Hoja de ruta](../ROADMAP.md)

## Licencia

[MIT](../LICENSE-MIT). go-anything es un port a Go de [rust-anything](https://github.com/erkamyaman/rust-anything), de Erkam Yaman; consulta [NOTICE](../NOTICE).
