package syntax

import (
	"fmt"
	"sync"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Grammars of the other source languages register here, each from a file of its own in this
// package (`internal/syntax/ruby.go`, `internal/syntax/c.go`, ...), so adding a language never
// edits a file another language needs:
//
//	const Ruby Grammar = "ruby"
//
//	func init() { Register(Ruby, func() *sitter.Language { return sitter.NewLanguage(ruby.Language()) }) }
//
// Python, JavaScript, TypeScript and TSX stay in syntax.go.

var (
	registeredMu sync.RWMutex
	registered   = map[Grammar]func() *sitter.Language{}
)

// Register adds a grammar. Registering one name twice panics: two files would answer for it.
func Register(g Grammar, load func() *sitter.Language) {
	registeredMu.Lock()
	defer registeredMu.Unlock()
	if _, dup := registered[g]; dup {
		panic(fmt.Sprintf("syntax: grammar %q registered twice", g))
	}
	registered[g] = load
}

func registeredLanguage(g Grammar) (*sitter.Language, bool) {
	registeredMu.RLock()
	load, ok := registered[g]
	registeredMu.RUnlock()
	if !ok {
		return nil, false
	}
	return load(), true
}
