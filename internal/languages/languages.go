// Package languages links in every source language's plugin (internal/lang/<x>), so the
// commands that read originals find them: import it for its side effect,
//
//	import _ "github.com/boracomet/go-anything/internal/languages"
//
// A language adds one file here that imports its plugin; nothing else imports the plugins one
// by one. The other parts of a language (its driver, wrapper, enable block, ...) register from
// files in the packages that run those steps (docs/adding-a-language.md).
package languages
