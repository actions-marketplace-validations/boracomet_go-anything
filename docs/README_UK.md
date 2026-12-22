<!-- A short translation of README.md. How it is kept: docs/translations.md -->
# Go Anything

[English](../README.md) · [Türkçe](README_TR.md) · [Deutsch](README_DE.md) · [Español](README_ES.md) · [Français](README_FR.md) · [Português](README_PT.md) · [Italiano](README_IT.md) · [Nederlands](README_NL.md) · [Polski](README_PL.md) · [Русский](README_RU.md) · Українська · [العربية](README_AR.md) · [हिन्दी](README_HI.md) · [日本語](README_JA.md) · [한국어](README_KO.md) · [简体中文](README_ZH.md)

**Перенесіть застосунок на Go і перевірте, що він поводиться так само.**

> Це короткий переклад. Повний і актуальний текст: [README](../README.md) англійською.

## Швидкий старт

Вставте це у свого агента для програмування:

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

Або встановіть самостійно:

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # Go 1.25+, C compiler
go-anything setup
go-anything doctor
```

`setup` додає інструмент до Claude Code, Codex, Cursor, Gemini CLI, OpenCode та VS Code. `doctor` перевіряє середовища, потрібні оригіналу. Homebrew, Scoop, `.deb`, `.rpm` і готові файли: [install](install.md).

> [!WARNING]
> Запис виконує справжній код оригіналу. Працюйте з копією та під'єднуйте сервер до тестової бази даних.

## Як це працює

1. `go-anything analyze <repo>`: упорядковує, що варто переносити.
2. `go-anything bridge <repo> <unit>`: створює модуль Go для заповнення та обгортку, яку завантажує код, що викликає.
3. `go-anything record <module>`: запускає оригінал і зберігає, що кожен виклик повертає, яку помилку видає і що друкує.
4. `go-anything diff <module>`: повторює кожен записаний випадок на порті в Go.
5. `go-anything gate <module>`: вирішує, чи готовий порт: усі випадки збігаються, код чистий, і жодну відповідь не скопійовано із запису.
6. `go-anything enable <module>`: перемикає виклики на Go; `disable` повертає назад.

`go-anything go --agent "claude" -- <workload>` виконує ці кроки за один запуск; порт пише ваш агент.

Повністю переносяться також програми командного рядка й сервери: `app record`, `app front-door`, `app replay`, `app lift`. Laravel переходить на Laravel Go, Spring Boot на `net/http`.

Успішна перевірка охоплює виконані випадки, а не весь застосунок.

## Підтримувані мови

TypeScript/JavaScript, Python, Rust, Ruby, Java, C, C#, PHP, Kotlin, PowerShell, Swift. Що запускалося для кожної: [STATUS](STATUS.md).

## Далі

- [Як це працює](how-it-works.md)
- [Команди](tools.md)
- [Що працює і чого бракує](STATUS.md)
- [Посібники з міграції](skills.md)
- [Зміни](../CHANGELOG.md)
- [План розвитку](../ROADMAP.md)

## Ліцензія

[MIT](../LICENSE-MIT). go-anything є портом [rust-anything](https://github.com/erkamyaman/rust-anything) Еркама Ямана на Go; див. [NOTICE](../NOTICE).
