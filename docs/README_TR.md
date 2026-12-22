<!-- A short translation of README.md. How it is kept: docs/translations.md -->
# Go Anything

[English](../README.md) · Türkçe · [Deutsch](README_DE.md) · [Español](README_ES.md) · [Français](README_FR.md) · [Português](README_PT.md) · [Italiano](README_IT.md) · [Nederlands](README_NL.md) · [Polski](README_PL.md) · [Русский](README_RU.md) · [Українська](README_UK.md) · [العربية](README_AR.md) · [हिन्दी](README_HI.md) · [日本語](README_JA.md) · [한국어](README_KO.md) · [简体中文](README_ZH.md)

**Uygulamanı Go'ya taşı ve hâlâ aynı davrandığını kontrol et.**

> Bu kısa bir çeviridir. Tam ve güncel metin İngilizce [README](../README.md) dosyasındadır.

## Hızlı başlangıç

Bunu kodlama ajanına yapıştır:

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

Ya da kendin kur:

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # Go 1.25+, C compiler
go-anything setup
go-anything doctor
```

`setup`, aracı Claude Code, Codex, Cursor, Gemini CLI, OpenCode ve VS Code'a ekler. `doctor`, orijinal uygulamanın ihtiyaç duyduğu çalışma ortamlarını kontrol eder. Homebrew, Scoop, `.deb`, `.rpm` ve hazır dosyalar: [install](install.md).

> [!WARNING]
> Kayıt, orijinalin gerçek kodunu çalıştırır. Bir kopya üzerinde çalış ve sunucuyu bir test veritabanına bağla.

## Nasıl çalışır

1. `go-anything analyze <repo>`: neyi taşımanın değeceğini sıralar.
2. `go-anything bridge <repo> <unit>`: doldurulacak Go modülünü ve çağıranların yükleyeceği sarmalayıcıyı yazar.
3. `go-anything record <module>`: orijinali çalıştırır; her çağrının ne döndürdüğünü, hangi hatayı verdiğini ve ne yazdırdığını kaydeder.
4. `go-anything diff <module>`: kayıtlı her durumu Go portunda yeniden oynatır.
5. `go-anything gate <module>`: portun bittiğine karar verir: her durum eşleşmeli, kod temiz olmalı ve cevaplar kayıttan kopyalanmamış olmalı.
6. `go-anything enable <module>`: çağıranları Go'ya geçirir; `disable` geri alır.

`go-anything go --agent "claude" -- <workload>` bu adımları tek seferde yapar, portu kodlama ajanın yazar.

Komut satırı araçları ve sunucular bütün olarak da taşınır: `app record`, `app front-door`, `app replay`, `app lift`. Laravel, Laravel Go'ya; Spring Boot, `net/http`'ye geçer.

Geçen bir kontrol yalnızca çalıştırılan durumları kapsar, uygulamanın tamamını değil.

## Desteklenen diller

TypeScript/JavaScript, Python, Rust, Ruby, Java, C, C#, PHP, Kotlin, PowerShell, Swift. Her biri için neyin çalıştırıldığı: [STATUS](STATUS.md).

## Devamı

- [Nasıl çalışır](how-it-works.md)
- [Komutlar](tools.md)
- [Ne çalışıyor, ne eksik](STATUS.md)
- [Geçiş rehberleri](skills.md)
- [Değişiklikler](../CHANGELOG.md)
- [Yol haritası](../ROADMAP.md)

## Lisans

[MIT](../LICENSE-MIT). go-anything, Erkam Yaman'ın [rust-anything](https://github.com/erkamyaman/rust-anything) projesinin Go portudur; bkz. [NOTICE](../NOTICE).
