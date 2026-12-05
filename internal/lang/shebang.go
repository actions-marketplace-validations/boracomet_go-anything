package lang

import (
	"bytes"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// Shebang is the language an executable script without an extension names on its `#!` line
// (`#!/usr/bin/env python3`, `#!/usr/bin/node`, `#!/usr/bin/env -S ruby -w`), or "" when the
// file has an extension, cannot be read, or names another interpreter. rel is relative to root,
// with `/`. Only the first line is read.
func Shebang(root, rel string) core.Lang {
	if strings.Contains(path.Base(rel), ".") {
		return ""
	}
	f, err := os.Open(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return ""
	}
	defer f.Close()
	head := make([]byte, 256)
	n, err := io.ReadFull(f, head)
	if err != nil && n == 0 {
		return ""
	}
	return ShebangLine(head[:n])
}

// ShebangLine is the language the first line of text names as its interpreter, or "".
func ShebangLine(text []byte) core.Lang {
	text = bytes.TrimPrefix(text, []byte{0xEF, 0xBB, 0xBF})
	if !bytes.HasPrefix(text, []byte("#!")) {
		return ""
	}
	line := string(text[2:])
	if i := strings.IndexAny(line, "\r\n"); i >= 0 {
		line = line[:i]
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return ""
	}
	prog := path.Base(fields[0])
	if prog == "env" {
		// `env -S python3 -u`, `env PYTHONUNBUFFERED=1 python3`: the first word that is
		// neither an option nor a variable is the interpreter.
		prog = ""
		for _, w := range fields[1:] {
			if strings.HasPrefix(w, "-") || strings.Contains(w, "=") {
				continue
			}
			prog = path.Base(w)
			break
		}
	}
	return interpreter(prog)
}

// interpreter maps an interpreter's program name to its language.
func interpreter(prog string) core.Lang {
	versioned := func(name string) bool {
		rest, ok := strings.CutPrefix(prog, name)
		return ok && strings.Trim(rest, "0123456789.") == ""
	}
	switch {
	case versioned("python"), prog == "pypy", prog == "pypy3":
		return core.LangPython
	case prog == "node", prog == "nodejs", prog == "bun", prog == "deno", prog == "tsx", prog == "ts-node":
		return core.LangTS
	case versioned("ruby"):
		return core.LangRuby
	case versioned("php"):
		return core.LangPHP
	case prog == "pwsh", prog == "powershell", prog == "pwsh-preview":
		return core.LangPowerShell
	}
	return ""
}
