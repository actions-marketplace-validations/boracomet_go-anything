package standing

// What `obligations fallbacks` needs of the front door, which go-anything does not have yet
// (rust-anything's src/front_door.rs and src/front_door_journal.rs.in): the folder and the state
// file it keeps, the kind of the application written in that state, and the journal writer the
// generated front door embeds. The reader takes its bounds (MAX_FILE, MAX_LINE, the status range)
// from the writer, so the writer never produces a line the reader refuses; the writer is kept
// here, next to the reader, until the front door is ported and takes it.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/core"
)

const (
	// AppDir is the front door's folder, from the repository root (`rust/app`).
	AppDir = core.GoDir + "/app"
	// StateFile is the front door's state, in AppDir (`rust-anything.json`).
	StateFile = core.ManifestFile
)

// AppKind is the kind of the application behind the front door.
type AppKind int

const (
	AppCLI AppKind = iota
	AppHTTP
	AppLibrary
)

func (k AppKind) String() string {
	switch k {
	case AppHTTP:
		return "http"
	case AppLibrary:
		return "library"
	}
	return "cli"
}

// UnmarshalJSON reads the lowercase name the state writes.
func (k *AppKind) UnmarshalJSON(data []byte) error {
	switch string(data) {
	case `"cli"`:
		*k = AppCLI
	case `"http"`:
		*k = AppHTTP
	case `"library"`:
		*k = AppLibrary
	default:
		return fmt.Errorf("unknown variant %s, expected one of `cli`, `http`, `library`", data)
	}
	return nil
}

// doorState is the part of the front door's state that the fallbacks read: the kind, absent for
// a CLI. The other fields are named so that a state without them is refused like the reference
// refuses it (`schema`, `name` and `commands` are required there).
type doorState struct {
	Schema   *string  `json:"schema"`
	Name     *string  `json:"name"`
	Commands []string `json:"commands"`
	Kind     AppKind  `json:"kind"`
}

// The journal writer of the generated front door (front_door_journal.rs.in).
const (
	// journalMaxFile: a journal that already holds this much takes no more lines.
	journalMaxFile int64 = 1024 * 1024
	// journalMaxLine: a line longer than this is replaced by a `skipped` line.
	journalMaxLine = 64 * 1024
	// The HTTP statuses a line carries; any other status is written as no answer.
	httpStatusMin uint16 = 100
	httpStatusMax uint16 = 999
)

// journalFNV is FNV-1a 64 as 16 lowercase hexadecimal digits.
func journalFNV(b []byte) string {
	var h uint64 = 0xcbf29ce484222325
	for _, c := range b {
		h ^= uint64(c)
		h *= 0x100000001b3
	}
	return fmt.Sprintf("%016x", h)
}

// journalQuote is text as a JSON string: `"` and `\` escaped, characters below 0x20 as \u00XX,
// the rest as is. text is valid UTF-8.
func journalQuote(text string, out *strings.Builder) {
	out.WriteByte('"')
	for _, c := range text {
		switch {
		case c == '"':
			out.WriteString(`\"`)
		case c == '\\':
			out.WriteString(`\\`)
		case c < 0x20:
			fmt.Fprintf(out, `\u%04x`, c)
		default:
			out.WriteRune(c)
		}
	}
	out.WriteByte('"')
}

// journalCLILine is the line of one fallback of a command line. An argument that is not UTF-8
// is written with U+FFFD in its place and the line says `lossy`.
func journalCLILine(args []string, stdin []byte, hasStdin bool, status uint8) string {
	lossy := false
	var line strings.Builder
	line.WriteString(`{"v":1,"kind":"cli","args":[`)
	for i, arg := range args {
		if i > 0 {
			line.WriteByte(',')
		}
		if !utf8.ValidString(arg) {
			lossy = true
			arg = strings.ToValidUTF8(arg, "�")
		}
		journalQuote(arg, &line)
	}
	line.WriteByte(']')
	if lossy {
		line.WriteString(`,"lossy":true`)
	}
	if hasStdin {
		fmt.Fprintf(&line, `,"stdin_bytes":%d,"stdin_fnv":"%s"`, len(stdin), journalFNV(stdin))
	}
	fmt.Fprintf(&line, `,"status":%d}`, status)
	return journalBounded(line.String())
}

// journalHTTPLine is the line of one fallback of a request; status is nil when the original did
// not answer.
func journalHTTPLine(method, path string, body []byte, status *uint16) string {
	if !strings.HasPrefix(path, "/") {
		return journalSkipped(len(path), []byte(path))
	}
	var line strings.Builder
	line.WriteString(`{"v":1,"kind":"http","method":`)
	journalQuote(strings.ToValidUTF8(method, "�"), &line)
	line.WriteString(`,"path":`)
	journalQuote(strings.ToValidUTF8(path, "�"), &line)
	if len(body) > 0 {
		fmt.Fprintf(&line, `,"body_bytes":%d,"body_fnv":"%s"`, len(body), journalFNV(body))
	}
	if status != nil && *status >= httpStatusMin && *status <= httpStatusMax {
		fmt.Fprintf(&line, `,"status":%d`, *status)
	}
	line.WriteByte('}')
	return journalBounded(line.String())
}

// journalSkipped stands for what was not written: its size and its digest, so that two
// fallbacks of one size are two entries.
func journalSkipped(n int, what []byte) string {
	return fmt.Sprintf(`{"v":1,"kind":"skipped","bytes":%d,"fnv":"%s"}`, n, journalFNV(what))
}

func journalBounded(line string) string {
	if len(line) > journalMaxLine {
		return journalSkipped(len(line), []byte(line))
	}
	return line
}

// journalAppendTo appends line and a newline in one write to the regular file path, unless the
// journal is already full. It never opens anything else (a named pipe with no reader would hold
// the process) and swallows every failure. The check that the file is not the process's own
// stdout or stderr is the front door's, and is not ported here.
func journalAppendTo(path, line string) {
	if meta, err := os.Stat(path); err == nil {
		if !meta.Mode().IsRegular() {
			return
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	// The path may have changed between the two looks: judge what was opened.
	meta, err := f.Stat()
	if err != nil || !meta.Mode().IsRegular() || meta.Size() >= journalMaxFile {
		return
	}
	_, _ = f.Write([]byte(line + "\n"))
}
