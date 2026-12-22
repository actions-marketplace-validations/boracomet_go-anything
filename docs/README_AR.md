<!-- A short translation of README.md. How it is kept: docs/translations.md -->
<div dir="rtl">

# Go Anything

[English](../README.md) · [Türkçe](README_TR.md) · [Deutsch](README_DE.md) · [Español](README_ES.md) · [Français](README_FR.md) · [Português](README_PT.md) · [Italiano](README_IT.md) · [Nederlands](README_NL.md) · [Polski](README_PL.md) · [Русский](README_RU.md) · [Українська](README_UK.md) · العربية · [हिन्दी](README_HI.md) · [日本語](README_JA.md) · [한국어](README_KO.md) · [简体中文](README_ZH.md)

**انقل تطبيقك إلى Go وتحقق من أنه ما زال يتصرف بالطريقة نفسها.**

> هذه ترجمة قصيرة. النص الكامل والمحدّث هو [README](../README.md) بالإنجليزية.

## بداية سريعة

الصق هذا في وكيل البرمجة لديك:

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

أو ثبّته بنفسك:

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # Go 1.25+, C compiler
go-anything setup
go-anything doctor
```

يضيف `setup` الأداة إلى Claude Code وCodex وCursor وGemini CLI وOpenCode وVS Code. ويفحص `doctor` بيئات التشغيل التي يحتاجها الأصل. Homebrew وScoop و`.deb` و`.rpm` والملفات الجاهزة: [install](install.md).

> [!WARNING]
> التسجيل يشغّل الشيفرة الحقيقية للأصل. اعمل على نسخة، واربط الخادم بقاعدة بيانات للاختبار.

## كيف يعمل

1. `go-anything analyze <repo>`: يرتّب ما يستحق النقل.
2. `go-anything bridge <repo> <unit>`: يكتب وحدة Go لتكملها والغلاف الذي يحمّله المستدعون.
3. `go-anything record <module>`: يشغّل الأصل ويحفظ ما يعيده كل استدعاء وما يرميه من أخطاء وما يطبعه.
4. `go-anything diff <module>`: يعيد تشغيل كل حالة مسجلة على نسخة Go.
5. `go-anything gate <module>`: يقرّر متى يكتمل النقل: كل الحالات متطابقة، والشيفرة نظيفة، ولم تُنسخ أي إجابة من التسجيل.
6. `go-anything enable <module>`: يحوّل المستدعين إلى Go، و`disable` يعيدهم.

ينفّذ `go-anything go --agent "claude" -- <workload>` هذه الخطوات دفعة واحدة، ويكتب وكيلك شيفرة Go.

تُنقل أيضًا أدوات سطر الأوامر والخوادم كاملة: `app record`, `app front-door`, `app replay`, `app lift`. ينتقل Laravel إلى Laravel Go وSpring Boot إلى `net/http`.

النجاح يغطي الحالات التي شُغّلت، لا التطبيق كله.

## اللغات المدعومة

TypeScript/JavaScript, Python, Rust, Ruby, Java, C, C#, PHP, Kotlin, PowerShell, Swift. ما شُغّل لكل لغة: [STATUS](STATUS.md).

## المزيد

- [كيف يعمل](how-it-works.md)
- [الأوامر](tools.md)
- [ما يعمل وما ينقص](STATUS.md)
- [أدلة النقل](skills.md)
- [التغييرات](../CHANGELOG.md)
- [خارطة الطريق](../ROADMAP.md)

## الرخصة

[MIT](../LICENSE-MIT). ‏go-anything نسخة Go من [rust-anything](https://github.com/erkamyaman/rust-anything) لصاحبه Erkam Yaman؛ راجع [NOTICE](../NOTICE).

</div>
