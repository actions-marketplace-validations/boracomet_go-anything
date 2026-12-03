package effects

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/unicode"
)

const maxDepth = 16

// mailHeaders are what a reader sees or a reply goes by, in this order. `Date`, `Message-ID` and
// the mailer's own `X-Mailer` differ on every send, so they are left out.
var mailHeaders = [][2]string{
	{"from", "From"}, {"sender", "Sender"}, {"to", "To"}, {"cc", "Cc"}, {"reply-to", "Reply-To"},
	{"subject", "Subject"}, {"in-reply-to", "In-Reply-To"}, {"references", "References"},
	{"list-unsubscribe", "List-Unsubscribe"}, {"list-id", "List-Id"}, {"x-priority", "X-Priority"},
	{"importance", "Importance"}, {"priority", "Priority"},
}

// FormatEmail turns a raw SMTP DATA payload into a view that does not depend on the mailer:
// decoded headers (From, To, Cc, Subject, ...), then each leaf MIME part (`part <type>` and its
// decoded text, or `attachment <name> (<type>, <size>, sha256:<hex>)`).
func FormatEmail(raw string) string {
	headers, body := splitHeadersBody(strings.ReplaceAll(raw, "\r\n", "\n"))
	var out strings.Builder
	for _, h := range mailHeaders {
		var values []string
		for _, kv := range headers {
			if kv[0] == h[0] {
				if v := decodeHeaderValue(kv[1]); v != "" {
					values = append(values, v)
				}
			}
		}
		if len(values) > 0 {
			fmt.Fprintf(&out, "%s: %s\n", h[1], strings.Join(values, ", "))
		}
	}
	for _, p := range collectParts(headers, body, 0, nil) {
		if p.attachment {
			size := fmt.Sprintf("%d bytes", len(p.bytes))
			if len(p.bytes) == 1 {
				size = "1 byte"
			}
			sum := sha256.Sum256(p.bytes)
			fmt.Fprintf(&out, "attachment %s (%s, %s, sha256:%s)\n", p.filename, p.mediaType, size, hex.EncodeToString(sum[:]))
			continue
		}
		out.WriteString("part " + p.mediaType + "\n")
		if t := strings.TrimRight(p.text, "\n"); t != "" {
			out.WriteString(t + "\n")
		}
	}
	return out.String()
}

type part struct {
	attachment bool
	mediaType  string
	text       string
	filename   string
	bytes      []byte
}

func findHeader(headers [][2]string, name string) (string, bool) {
	for _, kv := range headers {
		if kv[0] == name {
			return kv[1], true
		}
	}
	return "", false
}

func collectParts(headers [][2]string, body string, depth int, out []part) []part {
	ctRaw, ok := findHeader(headers, "content-type")
	if !ok {
		ctRaw = "text/plain"
	}
	mediaType, params := parseHeaderParams(ctRaw)
	if mediaType == "" {
		mediaType = "text/plain"
	}
	if b := params["boundary"]; depth < maxDepth && strings.HasPrefix(mediaType, "multipart/") && b != "" {
		for _, child := range splitMultipart(body, b) {
			h, cb := splitHeadersBody(child)
			out = collectParts(h, cb, depth+1, out)
		}
		return out
	}
	cte, _ := findHeader(headers, "content-transfer-encoding")
	var decoded []byte
	switch strings.ToLower(strings.TrimSpace(cte)) {
	case "base64":
		decoded = decodeBase64(body)
	case "quoted-printable":
		decoded, _ = io.ReadAll(quotedprintable.NewReader(strings.NewReader(body)))
	default:
		decoded = []byte(body)
	}
	dispType, dispParams := "", map[string]string{}
	if d, ok := findHeader(headers, "content-disposition"); ok {
		dispType, dispParams = parseHeaderParams(d)
	}
	filename, named := dispParams["filename"]
	if !named {
		filename, named = params["name"]
	}
	if dispType == "attachment" || named || !strings.HasPrefix(mediaType, "text/") {
		if !named {
			filename = "unnamed"
		}
		return append(out, part{attachment: true, mediaType: mediaType, filename: filename, bytes: decoded})
	}
	charset := params["charset"]
	if charset == "" {
		charset = "utf-8"
	}
	text := strings.ReplaceAll(decodeCharset(decoded, charset), "\r\n", "\n")
	return append(out, part{mediaType: mediaType, text: text})
}

// splitHeadersBody splits a message or part (with `\n` line ends) into unfolded
// (lower-case name, value) headers and the body.
func splitHeadersBody(input string) ([][2]string, string) {
	var block, body string
	switch {
	case strings.HasPrefix(input, "\n"):
		block, body = "", input[1:]
	case strings.Contains(input, "\n\n"):
		i := strings.Index(input, "\n\n")
		block, body = input[:i], input[i+2:]
	default:
		first, _, _ := strings.Cut(input, "\n")
		if input != "" && strings.Contains(first, ":") {
			block, body = input, ""
		} else {
			block, body = "", input
		}
	}
	var headers [][2]string
	for _, line := range strings.Split(block, "\n") {
		switch {
		case line == "":
		case line[0] == ' ' || line[0] == '\t':
			if n := len(headers); n > 0 {
				if headers[n-1][1] != "" {
					headers[n-1][1] += " "
				}
				headers[n-1][1] += strings.TrimSpace(line)
			}
		default:
			if name, val, ok := strings.Cut(line, ":"); ok {
				headers = append(headers, [2]string{strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(val)})
			}
		}
	}
	return headers, body
}

// splitMultipart splits a multipart body by `--boundary` and `--boundary--` lines.
func splitMultipart(body, boundary string) []string {
	delim, closing := "--"+boundary, "--"+boundary+"--"
	var parts []string
	start := -1
	pos := 0
	for pos <= len(body) {
		rest := body[pos:]
		line, next := rest, len(body)+1
		if i := strings.IndexByte(rest, '\n'); i >= 0 {
			line, next = rest[:i], pos+i+1
		}
		t := strings.TrimRight(line, " \t")
		if t == delim || t == closing {
			if start >= 0 {
				// The line end right before the delimiter belongs to the delimiter.
				parts = append(parts, body[start:max(pos-1, start)])
			}
			if t == closing {
				return parts
			}
			start = min(next, len(body))
		}
		if next > len(body) {
			break
		}
		pos = next
	}
	if start >= 0 && start < len(body) {
		parts = append(parts, body[start:])
	}
	return parts
}

// parseHeaderParams reads a structured header like `text/plain; charset="utf-8"`.
func parseHeaderParams(raw string) (string, map[string]string) {
	mediaType, params, err := mime.ParseMediaType(raw)
	if err != nil {
		// What Go's parser refuses (a stray `;`, an unquoted special): split by hand.
		params = map[string]string{}
		segs := strings.Split(raw, ";")
		mediaType = strings.ToLower(strings.TrimSpace(segs[0]))
		for _, s := range segs[1:] {
			if k, v, ok := strings.Cut(s, "="); ok {
				params[strings.ToLower(strings.TrimSpace(k))] = strings.Trim(strings.TrimSpace(v), `"`)
			}
		}
	}
	for k, v := range params {
		params[k] = decodeHeaderValue(v)
	}
	return mediaType, params
}

// decodeHeaderValue decodes RFC 2047 encoded words in a header value, ignoring the space
// between two adjacent ones; adjacent words of one charset are joined before decoding, so a
// character split across two words decodes.
func decodeHeaderValue(input string) string {
	rest := strings.TrimSpace(input)
	var out strings.Builder
	pendingCS := ""
	var pending []byte
	flush := func() {
		if len(pending) > 0 {
			cs := pendingCS
			if cs == "" {
				cs = "utf-8"
			}
			out.WriteString(decodeCharset(pending, cs))
			pending = nil
		}
		pendingCS = ""
	}
	for rest != "" {
		if cs, data, after, ok := parseEncodedWord(rest); ok {
			// ISO-2022-JP is stateful: joining two of its words puts their escape sequences
			// back to back, so each word decodes on its own.
			if isISO2022JP(cs) {
				flush()
				out.WriteString(decodeCharset(data, cs))
			} else {
				if !strings.EqualFold(pendingCS, cs) {
					flush()
					pendingCS = cs
				}
				pending = append(pending, data...)
			}
			rest = after
			ws := len(rest) - len(strings.TrimLeft(rest, " \t"))
			if ws > 0 {
				if _, _, _, ok := parseEncodedWord(rest[ws:]); ok {
					rest = rest[ws:]
				}
			}
			continue
		}
		flush()
		_, first := utf8.DecodeRuneInString(rest)
		if i := strings.Index(rest[first:], "=?"); i >= 0 {
			out.WriteString(rest[:i+first])
			rest = rest[i+first:]
		} else {
			out.WriteString(rest)
			break
		}
	}
	flush()
	return out.String()
}

func isISO2022JP(charset string) bool {
	enc, err := htmlindex.Get(charset)
	if err != nil {
		return false
	}
	name, _ := htmlindex.Name(enc)
	return name == "iso-2022-jp"
}

// parseEncodedWord reads `=?charset?B|Q?text?=` at the start of s.
func parseEncodedWord(s string) (string, []byte, string, bool) {
	if !strings.HasPrefix(s, "=?") {
		return "", nil, "", false
	}
	inner := s[2:]
	q1 := strings.IndexByte(inner, '?')
	if q1 <= 0 || q1+2 >= len(inner) || inner[q1+2] != '?' {
		return "", nil, "", false
	}
	charset, enc := inner[:q1], inner[q1+1]
	text := inner[q1+3:]
	end := strings.Index(text, "?=")
	if end < 0 {
		return "", nil, "", false
	}
	if i := strings.IndexByte(charset, '*'); i >= 0 { // RFC 2231 language
		charset = charset[:i]
	}
	word, after := text[:end], text[end+2:]
	switch enc {
	case 'B', 'b':
		return charset, decodeBase64(word), after, true
	case 'Q', 'q':
		return charset, decodeQWord(word), after, true
	}
	return "", nil, "", false
}

func hexVal(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	}
	return 0, false
}

func decodeQWord(in string) []byte {
	var out []byte
	for i := 0; i < len(in); i++ {
		switch b := in[i]; {
		case b == '_':
			out = append(out, ' ')
		case b == '=' && i+2 < len(in):
			hi, ok1 := hexVal(in[i+1])
			lo, ok2 := hexVal(in[i+2])
			if ok1 && ok2 {
				out = append(out, hi<<4|lo)
				i += 2
			} else {
				out = append(out, b)
			}
		default:
			out = append(out, b)
		}
	}
	return out
}

// decodeBase64 decodes leniently: line breaks and other bytes outside the alphabet are skipped.
func decodeBase64(in string) []byte {
	var out []byte
	var buf uint32
	bits := 0
	for i := 0; i < len(in); i++ {
		b := in[i]
		var v byte
		switch {
		case b >= 'A' && b <= 'Z':
			v = b - 'A'
		case b >= 'a' && b <= 'z':
			v = b - 'a' + 26
		case b >= '0' && b <= '9':
			v = b - '0' + 52
		case b == '+':
			v = 62
		case b == '/':
			v = 63
		case b == '=':
			return out
		default:
			continue
		}
		buf = buf<<6 | uint32(v)
		bits += 6
		if bits >= 8 {
			bits -= 8
			out = append(out, byte(buf>>bits))
		}
	}
	return out
}

// windows1252High is what windows-1252 puts in 0x80..0x9F; the five undefined bytes stay.
var windows1252High = []rune("€\u0081‚ƒ„…†‡ˆ‰Š‹Œ\u008dŽ\u008f\u0090‘’“”•–—˜™š›œ\u009džŸ")

func decodeCharset(b []byte, charset string) string {
	cs := strings.ToLower(strings.TrimSpace(charset))
	switch cs {
	case "windows-1252", "cp1252":
		var out strings.Builder
		for _, c := range b {
			if c >= 0x80 && c <= 0x9f {
				out.WriteRune(windows1252High[c-0x80])
			} else {
				out.WriteRune(rune(c))
			}
		}
		return out.String()
	case "iso-8859-1", "iso8859-1", "latin1", "latin-1":
		var out strings.Builder
		for _, c := range b {
			out.WriteRune(rune(c))
		}
		return out.String()
	case "utf-8", "utf8", "us-ascii", "ascii":
		if utf8.Valid(b) {
			return string(b)
		}
		return undecoded(b, "utf-8")
	}
	enc, err := htmlindex.Get(cs)
	if err != nil || enc == encoding.Replacement {
		// A charset this parser does not know (or WHATWG's replacement encoding, which would turn
		// every byte into U+FFFD): the bytes themselves, so two different texts never read as
		// the same one.
		return undecoded(b, cs)
	}
	orig := b
	if name, _ := htmlindex.Name(enc); name == "utf-16le" || name == "utf-16be" {
		// A `utf-16` label takes its byte order from the BOM (RFC 2781). Only the UTF-16 BOMs
		// are read: a UTF-8 BOM is data here.
		order := unicode.LittleEndian
		if name == "utf-16be" {
			order = unicode.BigEndian
		}
		switch {
		case len(b) >= 2 && b[0] == 0xff && b[1] == 0xfe:
			order, b = unicode.LittleEndian, b[2:]
		case len(b) >= 2 && b[0] == 0xfe && b[1] == 0xff:
			order, b = unicode.BigEndian, b[2:]
		}
		enc = unicode.UTF16(order, unicode.IgnoreBOM)
		if len(b)%2 != 0 {
			return undecoded(orig, cs)
		}
	}
	text, err := enc.NewDecoder().Bytes(b)
	if err != nil || bytes.ContainsRune(text, utf8.RuneError) {
		// Malformed input: the bytes, rather than a replacement character.
		return undecoded(orig, cs)
	}
	return string(text)
}

func undecoded(b []byte, charset string) string {
	return fmt.Sprintf("[%s bytes: %s]", charset, hex.EncodeToString(b))
}
