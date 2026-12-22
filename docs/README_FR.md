<!-- A short translation of README.md. How it is kept: docs/translations.md -->
# Go Anything

[English](../README.md) · [Türkçe](README_TR.md) · [Deutsch](README_DE.md) · [Español](README_ES.md) · Français · [Português](README_PT.md) · [Italiano](README_IT.md) · [Nederlands](README_NL.md) · [Polski](README_PL.md) · [Русский](README_RU.md) · [Українська](README_UK.md) · [العربية](README_AR.md) · [हिन्दी](README_HI.md) · [日本語](README_JA.md) · [한국어](README_KO.md) · [简体中文](README_ZH.md)

**Migrez votre application vers Go et vérifiez qu'elle se comporte toujours de la même façon.**

> Ceci est une traduction courte. Le texte complet et à jour est le [README](../README.md) en anglais.

## Démarrage rapide

Collez ceci dans votre agent de code :

```text
Install Go Anything with go install github.com/boracomet/go-anything/cmd/go-anything@latest, then run go-anything setup. Run go-anything go -- <slow command of this app> and finish the port until go-anything gate passes.
```

Ou installez-le vous-même :

```sh
go install github.com/boracomet/go-anything/cmd/go-anything@latest   # Go 1.25+, C compiler
go-anything setup
go-anything doctor
```

`setup` l'ajoute à Claude Code, Codex, Cursor, Gemini CLI, OpenCode et VS Code. `doctor` vérifie les environnements dont l'original a besoin. Homebrew, Scoop, `.deb`, `.rpm` et binaires : [install](install.md).

> [!WARNING]
> L'enregistrement exécute le vrai code de l'original. Travaillez sur une copie et reliez le serveur à une base de test.

## Fonctionnement

1. `go-anything analyze <repo>`: classe ce qui vaut la peine d'être porté.
2. `go-anything bridge <repo> <unit>`: écrit le module Go à compléter et l'enveloppe que chargent les appelants.
3. `go-anything record <module>`: exécute l'original et enregistre ce que chaque appel renvoie, lève et affiche.
4. `go-anything diff <module>`: rejoue chaque cas enregistré sur le port Go.
5. `go-anything gate <module>`: décide quand le port est terminé : tous les cas correspondent, le code est propre et aucune réponse n'est copiée de l'enregistrement.
6. `go-anything enable <module>`: fait passer les appelants à Go ; `disable` revient en arrière.

`go-anything go --agent "claude" -- <workload>` enchaîne ces étapes ; votre agent écrit le port.

Les outils en ligne de commande et les serveurs se portent aussi en entier : `app record`, `app front-door`, `app replay`, `app lift`. Laravel passe à Laravel Go et Spring Boot à `net/http`.

Une réussite couvre les cas exécutés, pas toute l'application.

## Langages pris en charge

TypeScript/JavaScript, Python, Rust, Ruby, Java, C, C#, PHP, Kotlin, PowerShell, Swift. Ce qui a été exécuté pour chacun : [STATUS](STATUS.md).

## Pour aller plus loin

- [Fonctionnement](how-it-works.md)
- [Commandes](tools.md)
- [Ce qui marche, ce qui manque](STATUS.md)
- [Guides de migration](skills.md)
- [Changements](../CHANGELOG.md)
- [Feuille de route](../ROADMAP.md)

## Licence

[MIT](../LICENSE-MIT). go-anything est un port en Go de [rust-anything](https://github.com/erkamyaman/rust-anything), d'Erkam Yaman ; voir [NOTICE](../NOTICE).
