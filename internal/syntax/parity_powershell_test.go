package syntax

import (
	"fmt"
	"strings"
	"testing"
)

// Ports of the PowerShell tests of rust-anything's src/lang/syntax.rs.

var psComment = []string{"#", "<#"}

func psLoc(text string) int { return CodeLines(text, psComment) }

func TestParityPowerShellBlockCommentHelpIsNotCode(t *testing.T) {
	ps := "function Add-One {\n    <#\n    .SYNOPSIS\n    Adds one.\n    .DESCRIPTION\n    Adds one to the number it is given.\n    #>\n" +
		"    param([int]$n)\n    $n + 1\n}\nExport-ModuleMember -Function Add-One\n"
	if got := psLoc(ps); got != 5 {
		t.Errorf("help block: %d lines of code, want 5", got)
	}
	if got := psLoc("<# Adds one. #>\n$n + 1\n"); got != 1 {
		t.Errorf("one-line block: %d, want 1", got)
	}
}

func TestParityPowerShellDelimitersAfterACommentOrInAStringOpenNoBlock(t *testing.T) {
	for _, c := range []struct {
		text string
		want int
	}{
		{"# note <#\n$n + 1\n", 1},
		{"$n + 1 # trailing <#\n$m + 1\n", 2},
		{"$n + 1 <# note #> # trailing\n$m + 1\n", 2},
		{"$s = \"<#\"\n$n + 1\n", 2},
		{"$s = '<# #>'\n$n + 1\n", 2},
		{"$s = \"a `<# b\"\n$n + 1\n", 2},
		{"foo<#bar\n$n + 1\n", 2},
		{"$s = foo#bar\n$n + 1\n", 2},
		{"$n + 1;# note <#\n$m + 1\n", 2},
		{"($n);<# note #>\n$m + 1\n", 2},
		{"$s = `\"hi`\"\n<#\nhelp\n#>\n$n + 1\n", 2},
	} {
		if got := psLoc(c.text); got != c.want {
			t.Errorf("%q: %d lines of code, want %d", c.text, got, c.want)
		}
	}
}

func TestParityPowerShellStopParsingTailIsLiteralAndLeavesNoState(t *testing.T) {
	for _, tail := range []string{"\"unclosed", "<# not a block", "# a comment <#", "\" <# #> `"} {
		line := "git --% " + tail
		inBlock, quote := false, rune(0)
		if out := PowerShellOutside(line, &inBlock, &quote); out != line {
			t.Errorf("the literal tail is not kept: %q", out)
		}
		if inBlock || quote != 0 {
			t.Errorf("`%s` opened a block (%v) or a string (%q)", tail, inBlock, quote)
		}
	}
	inBlock, quote := false, rune(0)
	out := PowerShellOutside("$s = \"ok\" ; git --% \"unclosed", &inBlock, &quote)
	if !strings.Contains(out, "git --% \"unclosed") || quote != 0 || inBlock {
		t.Errorf("%q, block %v, quote %q", out, inBlock, quote)
	}
	inBlock, quote = false, 0
	PowerShellOutside("foo--% \"unclosed", &inBlock, &quote)
	if quote != '"' {
		t.Errorf("glued to a word, --%% is not the token: quote %q", quote)
	}
	if got := psLoc("git --% <# not a block\n$n + 1\n"); got != 2 {
		t.Errorf("%s", fmt.Sprint("a <# in the literal tail hid the next line: ", got))
	}
}
