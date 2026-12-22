<!-- A short translation of README.md. How it is kept: docs/translations.md -->
# Go Anything

[English](../README.md) · [Türkçe](README_TR.md) · [Deutsch](README_DE.md) · [Español](README_ES.md) · [Français](README_FR.md) · [Português](README_PT.md) · [Italiano](README_IT.md) · [Nederlands](README_NL.md) · [Polski](README_PL.md) · [Русский](README_RU.md) · [Українська](README_UK.md) · [العربية](README_AR.md) · [हिन्दी](README_HI.md) · 日本語 · [한국어](README_KO.md) · [简体中文](README_ZH.md)

**アプリを Go に移行し、動作が変わっていないことを確かめます。**

> これは短い翻訳です。完全で最新の内容は英語の [README](../README.md) にあります。

## クイックスタート

コーディングエージェントに次を貼り付けます:

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

または自分でインストールします:

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # Go 1.25+, C compiler
go-anything setup
go-anything doctor
```

`setup` は Claude Code、Codex、Cursor、Gemini CLI、OpenCode、VS Code に登録します。`doctor` は元のアプリに必要な実行環境を確認します。Homebrew、Scoop、`.deb`、`.rpm`、バイナリ: [install](install.md)

> [!WARNING]
> 記録では元のコードが実際に動きます。コピーの上で作業し、サーバーはテスト用データベースにつないでください。

## 仕組み

1. `go-anything analyze <repo>`: 移植する価値のあるものを順位付けします。
2. `go-anything bridge <repo> <unit>`: 中身を書くための Go モジュールと、呼び出し側が読み込むラッパーを作ります。
3. `go-anything record <module>`: 元のコードを実行し、各呼び出しの戻り値、エラー、出力を保存します。
4. `go-anything diff <module>`: 記録したすべてのケースを Go 版で再実行します。
5. `go-anything gate <module>`: 移植の完了を判定します。全ケースが一致し、コードに問題がなく、記録から答えを写していないことが条件です。
6. `go-anything enable <module>`: 呼び出し側を Go に切り替えます。`disable` で元に戻せます。

`go-anything go --agent "claude" -- <workload>` はこれらの手順をまとめて実行し、移植はエージェントが書きます。

コマンドラインツールやサーバー全体も移植できます: `app record`, `app front-door`, `app replay`, `app lift`。Laravel は Laravel Go へ、Spring Boot は `net/http` へ移行します。

合格が保証するのは実行したケースだけで、アプリ全体ではありません。

## 対応言語

TypeScript/JavaScript, Python, Rust, Ruby, Java, C, C#, PHP, Kotlin, PowerShell, Swift. 言語ごとに実行した内容: [STATUS](STATUS.md)

## 詳しく

- [仕組み](how-it-works.md)
- [コマンド](tools.md)
- [動くものと足りないもの](STATUS.md)
- [移行ガイド](skills.md)
- [変更履歴](../CHANGELOG.md)
- [ロードマップ](../ROADMAP.md)

## ライセンス

[MIT](../LICENSE-MIT)。go-anything は Erkam Yaman 氏の [rust-anything](https://github.com/erkamyaman/rust-anything) を Go に移植したものです。[NOTICE](../NOTICE) を参照してください。
