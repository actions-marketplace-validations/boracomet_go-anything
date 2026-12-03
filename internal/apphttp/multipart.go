package apphttp

import (
	"bytes"
	"path"
	"strconv"
	"strings"
)

// formPart is one `-F` field of a documented curl line.
type formPart struct {
	name        string
	filename    *string
	contentType *string
	data        []byte
}

// inferMime is the type curl gives a `-F name=@file` part, from the file's extension in any
// case.
func inferMime(file string) string {
	switch strings.ToLower(strings.TrimPrefix(path.Ext(file), ".")) {
	case "png":
		return "image/png"
	case "jpg", "jpeg":
		return "image/jpeg"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	case "pdf":
		return "application/pdf"
	case "json":
		return "application/json"
	case "xml":
		return "application/xml"
	case "html", "htm":
		return "text/html"
	case "txt", "csv":
		return "text/plain"
	}
	return "application/octet-stream"
}

// escapeParam is a value for a quoted `Content-Disposition` parameter: no line breaks, quotes
// and backslashes escaped.
func escapeParam(s string) string {
	s = strings.NewReplacer("\r", "", "\n", "").Replace(s)
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

// splitFormSegments splits at each `;` outside double quotes (a backslash escapes the next byte
// inside them).
func splitFormSegments(s string) []string {
	var out []string
	start, quoted := 0, false
	for i := 0; i < len(s); {
		switch {
		case s[i] == '\\' && quoted && i+1 < len(s):
			i += 2
		case s[i] == '"':
			quoted = !quoted
			i++
		case s[i] == ';' && !quoted:
			out = append(out, s[start:i])
			i++
			start = i
		default:
			i++
		}
	}
	return append(out, s[start:])
}

// unquoteFormValue unquotes a value that is one whole quoted string (`\"` and `\\` unescaped,
// other escapes kept); anything else is returned as it is.
func unquoteFormValue(s string) string {
	rest, ok := strings.CutPrefix(s, `"`)
	if !ok {
		return s
	}
	var out strings.Builder
	for i := 0; i < len(rest); i++ {
		switch c := rest[i]; c {
		case '\\':
			if i+1 >= len(rest) {
				return s
			}
			i++
			if next := rest[i]; next != '"' && next != '\\' {
				out.WriteByte('\\')
			}
			out.WriteByte(rest[i])
		case '"':
			if i+1 == len(rest) {
				return out.String()
			}
			return s
		default:
			out.WriteByte(c)
		}
	}
	return s
}

// withMultipartBoundary is a `Content-Type` the curl line gave, with its boundary replaced by
// the generated one.
func withMultipartBoundary(existing, boundary string) string {
	segments := splitFormSegments(existing)
	media := strings.TrimSpace(segments[0])
	if media == "" {
		media = "multipart/form-data"
	}
	out := media
	for _, param := range segments[1:] {
		trimmed := strings.TrimSpace(param)
		if trimmed == "" {
			continue
		}
		if k, _, ok := strings.Cut(trimmed, "="); ok && strings.EqualFold(strings.TrimSpace(k), "boundary") {
			continue
		}
		out += "; " + trimmed
	}
	return out + "; boundary=" + boundary
}

// parseFormPart reads one `-F name=value` (`@file` an upload, `<file` a file's contents,
// `;type=` and `;filename=` the part's own), or a `--form-string` (literal). `;headers=` and
// `;encoder=` are not supported: false.
func parseFormPart(spec string, literal bool, read func(string) ([]byte, bool)) (formPart, bool) {
	name, rest, ok := strings.Cut(spec, "=")
	if !ok || name == "" {
		return formPart{}, false
	}
	if literal {
		return formPart{name: name, data: []byte(rest)}, true
	}
	segments := splitFormSegments(rest)
	first := segments[0]
	var filename, typ *string
	trailing := ""
	for _, seg := range segments[1:] {
		trimmed := strings.TrimSpace(seg)
		switch {
		case strings.HasPrefix(trimmed, "type="):
			v := unquoteFormValue(strings.TrimSpace(trimmed[len("type="):]))
			typ = &v
		case strings.HasPrefix(trimmed, "filename="):
			v := unquoteFormValue(strings.TrimSpace(trimmed[len("filename="):]))
			filename = &v
		case strings.HasPrefix(trimmed, "headers="), strings.HasPrefix(trimmed, "encoder="):
			return formPart{}, false
		case typ != nil:
			// curl reads the parameters after `;type=` (`;charset=UTF-8`) as the media type's.
			*typ += ";" + trimmed
		default:
			trailing += ";" + seg
		}
	}
	value := func(v string) string { return unquoteFormValue(v) + trailing }
	if file, ok := strings.CutPrefix(first, "@"); ok {
		file = value(file)
		data, ok := read(file)
		if !ok {
			return formPart{}, false
		}
		if filename == nil {
			base := path.Base(file)
			filename = &base
		}
		if typ == nil {
			t := inferMime(file)
			typ = &t
		}
		return formPart{name: name, filename: filename, contentType: typ, data: data}, true
	}
	if file, ok := strings.CutPrefix(first, "<"); ok {
		data, ok := read(value(file))
		if !ok {
			return formPart{}, false
		}
		return formPart{name: name, contentType: typ, data: data}, true
	}
	return formPart{name: name, filename: filename, contentType: typ, data: []byte(value(first))}, true
}

// buildMultipart is the boundary and the body of a multipart form, the boundary one no part
// contains.
func buildMultipart(parts []formPart) (string, []byte) {
	boundary := "----GoAnythingFormBoundary7MA4YWxkTrZu0gW"
	for n := 1; ; n++ {
		clash := false
		for _, p := range parts {
			clash = clash || bytes.Contains(p.data, []byte(boundary))
		}
		if !clash {
			break
		}
		boundary = "----GoAnythingFormBoundary" + strconv.Itoa(n)
	}
	var out bytes.Buffer
	for _, p := range parts {
		out.WriteString("--" + boundary + "\r\nContent-Disposition: form-data; name=\"" + escapeParam(p.name) + "\"")
		if p.filename != nil {
			out.WriteString("; filename=\"" + escapeParam(*p.filename) + "\"")
		}
		out.WriteString("\r\n")
		if p.contentType != nil {
			out.WriteString("Content-Type: " + strings.NewReplacer("\r", "", "\n", "").Replace(*p.contentType) + "\r\n")
		}
		out.WriteString("\r\n")
		out.Write(p.data)
		out.WriteString("\r\n")
	}
	out.WriteString("--" + boundary + "--\r\n")
	return boundary, out.Bytes()
}
