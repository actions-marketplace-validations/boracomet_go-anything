package ts

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// `process` or the parser handed on, exported or taken apart, so that the environment variables
// and arguments read through it cannot be listed. The reference is `ts/leaks.rs`.

func (c *collector) findLeaks(root *sitter.Node) {}
