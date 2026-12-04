package original

// The fallback journal: one JSON line per fallback in the file GO_ANYTHING_FALLBACK_JOURNAL names.

import (
	"fmt"
	"os"
	"strings"
	"unicode/utf8"
)

const (
	journalMaxFile = 1024 * 1024
	journalMaxLine = 64 * 1024
	httpStatusMin  = 100
	httpStatusMax  = 999
)

// fnv is FNV-1a 64 as 16 lowercase hexadecimal digits.
func fnv(b []byte) string {
	hash := uint64(0xcbf29ce484222325)
	for _, c := range b {
		hash ^= uint64(c)
		hash *= 0x100000001b3
	}
	return fmt.Sprintf("%016x", hash)
}

func journalTarget() string { return os.Getenv(journalEnv) }

func journalEnabled() bool { return journalTarget() != "" }

// quote is text as a JSON string: '"' and '\' escaped, characters below 0x20 as \u00XX, the
// rest as is.
func quote(text string, b *strings.Builder) {
	b.WriteByte('"')
	for _, r := range text {
		switch {
		case r == '"':
			b.WriteString("\\\"")
		case r == '\\':
			b.WriteString("\\\\")
		case r < 0x20:
			fmt.Fprintf(b, "\\u%04x", r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
}

// cliLine is the line of one fallback of a command line; stdin is what the front door sent to
// the original, when it read it first.
func cliLine(args []string, stdin []byte, status int) string {
	var b strings.Builder
	b.WriteString("{\"v\":1,\"kind\":\"cli\",\"args\":[")
	lossy := false
	for i, a := range args {
		if i > 0 {
			b.WriteByte(',')
		}
		if !utf8.ValidString(a) {
			lossy = true
			a = strings.ToValidUTF8(a, "�")
		}
		quote(a, &b)
	}
	b.WriteByte(']')
	if lossy {
		b.WriteString(",\"lossy\":true")
	}
	if stdin != nil {
		fmt.Fprintf(&b, ",\"stdin_bytes\":%d,\"stdin_fnv\":\"%s\"", len(stdin), fnv(stdin))
	}
	fmt.Fprintf(&b, ",\"status\":%d}", status&0xff)
	return bounded(b.String())
}

// httpLine is the line of one fallback of a request; status < 0 when the original did not
// answer.
func httpLine(method, path string, body []byte, status int) string {
	if !strings.HasPrefix(path, "/") {
		return skipped(len(path), []byte(path))
	}
	var b strings.Builder
	b.WriteString("{\"v\":1,\"kind\":\"http\",\"method\":")
	quote(method, &b)
	b.WriteString(",\"path\":")
	quote(path, &b)
	if len(body) > 0 {
		fmt.Fprintf(&b, ",\"body_bytes\":%d,\"body_fnv\":\"%s\"", len(body), fnv(body))
	}
	if status >= httpStatusMin && status <= httpStatusMax {
		fmt.Fprintf(&b, ",\"status\":%d", status)
	}
	b.WriteByte('}')
	return bounded(b.String())
}

// skipped stands for what was not written: its size and digest, so two different fallbacks of
// one size are two entries to the reader.
func skipped(n int, what []byte) string {
	return fmt.Sprintf("{\"v\":1,\"kind\":\"skipped\",\"bytes\":%d,\"fnv\":\"%s\"}", n, fnv(what))
}

func bounded(line string) string {
	if len(line) > journalMaxLine {
		return skipped(len(line), []byte(line))
	}
	return line
}

// appendTo appends line and a newline in one write to the regular file path, unless the journal
// is full or the file is this process's stdout or stderr. Every failure is swallowed.
func appendTo(path, line string) {
	if info, err := os.Stat(path); err == nil && !info.Mode().IsRegular() {
		return
	} else if err != nil && !os.IsNotExist(err) {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() >= journalMaxFile {
		return
	}
	for _, std := range []*os.File{os.Stdout, os.Stderr} {
		if s, err := std.Stat(); err == nil && os.SameFile(s, info) {
			return
		}
	}
	_, _ = f.Write([]byte(line + "\n"))
}

// recordCLI journals one fallback of a command line, after the original returned status.
func recordCLI(args []string, stdin []byte, status int) {
	if path := journalTarget(); path != "" {
		appendTo(path, cliLine(args, stdin, status))
	}
}

// recordHTTP journals one fallback of a request, after the original answered status (< 0: it
// did not).
func recordHTTP(method, path string, body []byte, status int) {
	if target := journalTarget(); target != "" {
		appendTo(target, httpLine(method, path, body, status))
	}
}
