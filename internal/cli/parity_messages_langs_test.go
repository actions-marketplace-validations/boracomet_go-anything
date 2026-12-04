package cli

import (
	"path/filepath"
	"testing"
)

// Ports of the per-language rows of rust-anything's tests/error_messages.rs
// (the_<language>_driver_compares_messages_when_asked). The reference runs each language's diff
// driver on two recorded errors of one class and expects 2 passed by class and 1 failed with
// RUST_ANYTHING_MESSAGES. go-anything compares in the Go harness for every language, so the same
// promise is held end to end: the real original is recorded, a port that throws the recorded
// class with another message passes `diff` by class and fails with `record --messages`, and the
// port that throws the recorded message passes (pcliWrongThenRight).

// pcliMessagesPort is a port of check(text) that throws class with msg for "".
func pcliMessagesPort(name, class, msg string) string {
	return "package port\n\nimport \"errors\"\n\nfunc " + name + "(text string) (string, error) {\n\tif text == \"\" {\n\t\treturn \"\", errors.New(\"" +
		class + ": " + msg + "\")\n\t}\n\treturn text, nil\n}\n"
}

func pcliMessagesRound(t *testing.T, files map[string]string, unit, fn, goName, class string) {
	t.Helper()
	files["inputs.jsonl"] = "{\"fn\": \"" + fn + "\", \"args\": [\"\"]}\n{\"fn\": \"" + fn + "\", \"args\": [\"ok\"]}\n"
	root := pcliProject(t, files)
	dir := pcliBridge(t, root, unit, "guard-messages-go")
	pcliWrongThenRight(t, dir, filepath.Join(root, "inputs.jsonl"),
		pcliMessagesPort(goName, class, "wrong text"),
		pcliMessagesPort(goName, class, "empty input"))
}

func TestParityCLIMessagesTheRubyPortIsHeldToTheRecordedMessageOnlyWithMessages(t *testing.T) {
	pcliNeed(t, "ruby", "go")
	pcliMessagesRound(t, map[string]string{
		"thrower.rb": "module Thrower\n  # @param text [String]\n  # @return [String]\n  def self.check(text)\n" +
			"    raise ArgumentError, \"empty input\" if text.empty?\n    text\n  end\nend\n",
	}, "thrower.rb", "check", "Check", "ArgumentError")
}

func TestParityCLIMessagesThePHPPortIsHeldToTheRecordedMessageOnlyWithMessages(t *testing.T) {
	pcliNeed(t, "php", "go")
	pcliMessagesRound(t, map[string]string{
		"thrower.php": "<?php\nfunction check(string $text): string { if ($text === \"\") { throw new InvalidArgumentException(\"empty input\"); } return $text; }\n",
	}, "thrower.php", "check", "Check", "InvalidArgumentException")
}

func TestParityCLIMessagesThePowerShellPortIsHeldToTheRecordedMessageOnlyWithMessages(t *testing.T) {
	pcliNeed(t, "pwsh", "go")
	pcliMessagesRound(t, map[string]string{
		"thrower.psm1": "function Test-Check {\n    [OutputType([string])]\n    param([string]$Text)\n" +
			"    if ($Text -eq \"\") { throw [System.ArgumentException]::new(\"empty input\") }\n    return $Text\n}\n" +
			"Export-ModuleMember -Function Test-Check\n",
	}, "thrower.psm1", "Test-Check", "TestCheck", "System.ArgumentException")
}

func TestParityCLIMessagesTheJavaPortIsHeldToTheRecordedMessageOnlyWithMessages(t *testing.T) {
	pcliNeed(t, "javac", "java", "go")
	pcliMessagesRound(t, map[string]string{
		"acme/Guard.java": "package acme;\npublic final class Guard {\n    public static String check(String text) {\n" +
			"        if (text.isEmpty()) throw new IllegalArgumentException(\"empty input\");\n        return text;\n    }\n}\n",
	}, "acme/Guard.java", "check", "Check", "IllegalArgumentException")
}

func TestParityCLIMessagesTheCSharpPortIsHeldToTheRecordedMessageOnlyWithMessages(t *testing.T) {
	pcliNeed(t, "dotnet", "go")
	pcliMessagesRound(t, map[string]string{
		"Guard.cs": "namespace Acme;\npublic static class Guard\n{\n    public static string Check(string text)\n    {\n" +
			"        if (text.Length == 0) throw new System.ArgumentException(\"empty input\");\n        return text;\n    }\n}\n",
	}, "Guard.cs", "Check", "Check", "System.ArgumentException")
}
