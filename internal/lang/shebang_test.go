package lang_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	_ "github.com/boracomet/go-anything/internal/languages"
)

func TestShebangNamesTheInterpreter(t *testing.T) {
	for line, want := range map[string]core.Lang{
		"#!/usr/bin/env python3\n":                   core.LangPython,
		"#!/usr/bin/python3.12 -u\n":                 core.LangPython,
		"#!/usr/bin/env -S python3 -X utf8\n":        core.LangPython,
		"#!/usr/bin/env PYTHONUNBUFFERED=1 python\n": core.LangPython,
		"#!/usr/bin/env node\n":                      core.LangTS,
		"#!/usr/local/bin/bun\n":                     core.LangTS,
		"#!/usr/bin/env ruby -w\n":                   core.LangRuby,
		"#!/usr/bin/env php\n<?php\n":                core.LangPHP,
		"#!/usr/bin/env pwsh\r\n":                    core.LangPowerShell,
		"\xEF\xBB\xBF#!/usr/bin/env python3\n":       core.LangPython,
		"#!/bin/sh\n":                                "",
		"#!/usr/bin/env perl\n":                      "",
		"#!/usr/bin/env pythonista\n":                "",
		"import os\n":                                "",
	} {
		if got := lang.ShebangLine([]byte(line)); got != want {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
}

func TestAnExtensionlessScriptIsDiscoveredByItsShebang(t *testing.T) {
	for _, c := range []struct {
		l    core.Lang
		text string
	}{
		{core.LangPython, "#!/usr/bin/env python3\ndef greet(name):\n    return 'hi ' + name\n"},
		{core.LangTS, "#!/usr/bin/env node\nexport function greet(name) { return 'hi ' + name }\n"},
		{core.LangRuby, "#!/usr/bin/env ruby\ndef greet(name)\n  'hi ' + name\nend\n"},
		{core.LangPHP, "#!/usr/bin/env php\n<?php\nfunction greet($name) { return 'hi ' . $name; }\n"},
		{core.LangPowerShell, "#!/usr/bin/env pwsh\nfunction Get-Greeting($Name) { \"hi $Name\" }\n"},
	} {
		dir := t.TempDir()
		// PowerShell discovery skips `bin/`, where .NET writes its build output.
		folder := "bin"
		if c.l == core.LangPowerShell {
			folder = "scripts"
		}
		if err := os.MkdirAll(filepath.Join(dir, folder), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, folder, "greet"), []byte(c.text), 0o755); err != nil {
			t.Fatal(err)
		}
		// A file with an extension is read by its extension, never by its first line.
		if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("#!/usr/bin/env python3\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		an, ok := analyze.Detect(dir)
		if !ok || an.Lang() != c.l {
			t.Errorf("%s: detected %v %v", c.l, an, ok)
			continue
		}
		ws, err := an.Discover(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(ws.Files) != 1 || ws.Files[0].Path != folder+"/greet" || ws.Files[0].Kind != lang.Source {
			t.Errorf("%s: %+v", c.l, ws.Files)
		}
	}
}
