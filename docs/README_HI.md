<!-- A short translation of README.md. How it is kept: docs/translations.md -->
# Go Anything

[English](../README.md) · [Türkçe](README_TR.md) · [Deutsch](README_DE.md) · [Español](README_ES.md) · [Français](README_FR.md) · [Português](README_PT.md) · [Italiano](README_IT.md) · [Nederlands](README_NL.md) · [Polski](README_PL.md) · [Русский](README_RU.md) · [Українська](README_UK.md) · [العربية](README_AR.md) · हिन्दी · [日本語](README_JA.md) · [한국어](README_KO.md) · [简体中文](README_ZH.md)

**अपने ऐप को Go में ले जाएँ और जाँचें कि वह पहले जैसा ही काम करता है।**

> यह एक छोटा अनुवाद है। पूरा और ताज़ा पाठ अंग्रेज़ी [README](../README.md) में है।

## जल्दी शुरू करें

इसे अपने कोडिंग एजेंट में चिपकाएँ:

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

या खुद इंस्टॉल करें:

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # Go 1.25+, C compiler
go-anything setup
go-anything doctor
```

`setup` इसे Claude Code, Codex, Cursor, Gemini CLI, OpenCode और VS Code में जोड़ता है। `doctor` उन रनटाइम की जाँच करता है जिनकी मूल ऐप को ज़रूरत है। Homebrew, Scoop, `.deb`, `.rpm` और तैयार फ़ाइलें: [install](install.md).

> [!WARNING]
> रिकॉर्डिंग मूल ऐप का असली कोड चलाती है। एक कॉपी पर काम करें और सर्वर को टेस्ट डेटाबेस से जोड़ें।

## यह कैसे काम करता है

1. `go-anything analyze <repo>`: बताता है कि क्या पोर्ट करना सबसे फ़ायदेमंद है।
2. `go-anything bridge <repo> <unit>`: भरने के लिए Go मॉड्यूल और वह रैपर लिखता है जिसे कॉल करने वाला कोड लोड करता है।
3. `go-anything record <module>`: मूल कोड चलाता है और सहेजता है कि हर कॉल क्या लौटाती है, कौन सी त्रुटि देती है और क्या छापती है।
4. `go-anything diff <module>`: हर रिकॉर्ड किए गए केस को Go पोर्ट पर दोबारा चलाता है।
5. `go-anything gate <module>`: तय करता है कि पोर्ट पूरा हुआ या नहीं: हर केस मेल खाए, कोड साफ़ हो और कोई जवाब रिकॉर्डिंग से कॉपी न किया गया हो।
6. `go-anything enable <module>`: कॉल करने वाले कोड को Go पर ले जाता है; `disable` वापस लाता है।

`go-anything go --agent "claude" -- <workload>` ये कदम एक बार में करता है; पोर्ट आपका एजेंट लिखता है।

पूरे कमांड-लाइन टूल और सर्वर भी पोर्ट होते हैं: `app record`, `app front-door`, `app replay`, `app lift`. Laravel से Laravel Go और Spring Boot से `net/http`।

पास होने का मतलब केवल चलाए गए केस हैं, पूरा ऐप नहीं।

## समर्थित भाषाएँ

TypeScript/JavaScript, Python, Rust, Ruby, Java, C, C#, PHP, Kotlin, PowerShell, Swift. हर भाषा के लिए क्या चलाया गया: [STATUS](STATUS.md).

## और जानकारी

- [यह कैसे काम करता है](how-it-works.md)
- [कमांड](tools.md)
- [क्या काम करता है और क्या बाकी है](STATUS.md)
- [माइग्रेशन गाइड](skills.md)
- [बदलाव](../CHANGELOG.md)
- [रोडमैप](../ROADMAP.md)

## लाइसेंस

[MIT](../LICENSE-MIT). go-anything, Erkam Yaman के [rust-anything](https://github.com/erkamyaman/rust-anything) का Go पोर्ट है; देखें [NOTICE](../NOTICE).
