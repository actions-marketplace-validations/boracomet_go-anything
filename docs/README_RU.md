<!-- A short translation of README.md. How it is kept: docs/translations.md -->
# Go Anything

[English](../README.md) · [Türkçe](README_TR.md) · [Deutsch](README_DE.md) · [Español](README_ES.md) · [Français](README_FR.md) · [Português](README_PT.md) · [Italiano](README_IT.md) · [Nederlands](README_NL.md) · [Polski](README_PL.md) · Русский · [Українська](README_UK.md) · [العربية](README_AR.md) · [हिन्दी](README_HI.md) · [日本語](README_JA.md) · [한국어](README_KO.md) · [简体中文](README_ZH.md)

**Перенесите приложение на Go и проверьте, что оно ведёт себя так же.**

> Это краткий перевод. Полный и актуальный текст: [README](../README.md) на английском.

## Быстрый старт

Вставьте это в своего агента для программирования:

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

Или установите сами:

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # Go 1.25+, C compiler
go-anything setup
go-anything doctor
```

`setup` добавляет инструмент в Claude Code, Codex, Cursor, Gemini CLI, OpenCode и VS Code. `doctor` проверяет среды, которые нужны оригиналу. Homebrew, Scoop, `.deb`, `.rpm` и готовые файлы: [install](install.md).

> [!WARNING]
> Запись выполняет настоящий код оригинала. Работайте с копией и подключайте сервер к тестовой базе данных.

## Как это работает

1. `go-anything analyze <repo>`: упорядочивает, что стоит переносить.
2. `go-anything bridge <repo> <unit>`: создаёт модуль Go для заполнения и обёртку, которую загружает вызывающий код.
3. `go-anything record <module>`: запускает оригинал и сохраняет, что каждый вызов возвращает, какую ошибку выдаёт и что печатает.
4. `go-anything diff <module>`: повторяет каждый записанный случай на порте в Go.
5. `go-anything gate <module>`: решает, готов ли порт: все случаи совпадают, код чистый, и ни один ответ не скопирован из записи.
6. `go-anything enable <module>`: переключает вызывающий код на Go; `disable` возвращает обратно.

`go-anything go --agent "claude" -- <workload>` выполняет эти шаги за один запуск; порт пишет ваш агент.

Целиком переносятся и программы командной строки, и серверы: `app record`, `app front-door`, `app replay`, `app lift`. Laravel переходит на Laravel Go, Spring Boot на `net/http`.

Успешная проверка охватывает выполненные случаи, а не всё приложение.

## Поддерживаемые языки

TypeScript/JavaScript, Python, Rust, Ruby, Java, C, C#, PHP, Kotlin, PowerShell, Swift. Что запускалось для каждого: [STATUS](STATUS.md).

## Дальше

- [Как это работает](how-it-works.md)
- [Команды](tools.md)
- [Что работает и чего нет](STATUS.md)
- [Руководства по миграции](skills.md)
- [Изменения](../CHANGELOG.md)
- [План развития](../ROADMAP.md)

## Лицензия

[MIT](../LICENSE-MIT). go-anything является портом [rust-anything](https://github.com/erkamyaman/rust-anything) Эркама Ямана на Go; см. [NOTICE](../NOTICE).
