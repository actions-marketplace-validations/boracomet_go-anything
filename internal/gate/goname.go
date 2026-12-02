package gate

import "github.com/boracomet/go-anything/internal/codegen"

// GoName is the name of an export in the port's Go. It is codegen.GoExported, the rule `bridge`
// writes the stubs of `port/port.go` by, so the two cannot differ.
func GoName(name string) string { return codegen.GoExported(name) }
