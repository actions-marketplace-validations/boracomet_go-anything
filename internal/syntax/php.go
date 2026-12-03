package syntax

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
	php "github.com/tree-sitter/tree-sitter-php/bindings/go"
)

// PHP is the grammar of `.php` files (the one with the `<?php` tag and the HTML around it).
const PHP Grammar = "php"

func init() { Register(PHP, func() *sitter.Language { return sitter.NewLanguage(php.LanguagePHP()) }) }
