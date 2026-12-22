<!-- A short translation of README.md. How it is kept: docs/translations.md -->
# Go Anything

[English](../README.md) · [Türkçe](README_TR.md) · [Deutsch](README_DE.md) · [Español](README_ES.md) · [Français](README_FR.md) · [Português](README_PT.md) · [Italiano](README_IT.md) · [Nederlands](README_NL.md) · [Polski](README_PL.md) · [Русский](README_RU.md) · [Українська](README_UK.md) · [العربية](README_AR.md) · [हिन्दी](README_HI.md) · [日本語](README_JA.md) · [한국어](README_KO.md) · 简体中文

**把你的应用迁移到 Go，并检查它的行为是否保持不变。**

> 这是简短译文。完整的最新内容请看英文 [README](../README.md)。

## 快速开始

把下面的内容粘贴给你的编程助手：

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

或者自己安装：

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # Go 1.25+, C compiler
go-anything setup
go-anything doctor
```

`setup` 会把它加入 Claude Code、Codex、Cursor、Gemini CLI、OpenCode 和 VS Code。`doctor` 检查原程序需要的运行环境。Homebrew、Scoop、`.deb`、`.rpm` 和二进制文件：[install](install.md)。

> [!WARNING]
> 录制会运行原程序的真实代码。请在副本上操作，并让服务器连接测试数据库。

## 工作方式

1. `go-anything analyze <repo>`: 按移植价值排序。
2. `go-anything bridge <repo> <unit>`: 生成待填写的 Go 模块，以及调用方加载的包装层。
3. `go-anything record <module>`: 运行原程序，保存每次调用的返回值、错误和输出。
4. `go-anything diff <module>`: 在 Go 版本上重放每个录制的用例。
5. `go-anything gate <module>`: 判断移植是否完成：所有用例一致，代码干净，且没有从录制中抄答案。
6. `go-anything enable <module>`: 把调用方切换到 Go；`disable` 可切换回来。

`go-anything go --agent "claude" -- <workload>` 一次完成这些步骤，由你的编程助手编写移植代码。

也可以移植整个命令行工具和服务器：`app record`, `app front-door`, `app replay`, `app lift`。Laravel 迁移到 Laravel Go，Spring Boot 迁移到 `net/http`。

通过只说明运行过的用例一致，不代表整个应用。

## 支持的语言

TypeScript/JavaScript, Python, Rust, Ruby, Java, C, C#, PHP, Kotlin, PowerShell, Swift. 每种语言实际运行过的内容：[STATUS](STATUS.md)。

## 更多

- [工作方式](how-it-works.md)
- [命令](tools.md)
- [哪些可用，哪些还缺](STATUS.md)
- [迁移指南](skills.md)
- [更新记录](../CHANGELOG.md)
- [路线图](../ROADMAP.md)

## 许可证

[MIT](../LICENSE-MIT)。go-anything 是 Erkam Yaman 的 [rust-anything](https://github.com/erkamyaman/rust-anything) 的 Go 移植版，见 [NOTICE](../NOTICE)。
