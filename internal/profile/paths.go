package profile

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// hasDrive reports whether a path starts with a Windows drive: `C:/` or `C:\`.
func hasDrive(p string) bool {
	if len(p) < 3 {
		return false
	}
	c := p[0]
	letter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
	return letter && p[1] == ':' && (p[2] == '/' || p[2] == '\\')
}

// fileURLPath is the path a `file://` URL names, percent-decoded. On Windows the URL is
// `file:///C:/...`; when root is a drive path the slash before the drive letter is dropped so the
// path compares with it. Under a Unix root `/C:/repo` the slash is part of the path and stays.
// ok is false when the text is not a file URL.
func fileURLPath(u, root string) (string, bool) {
	rest, ok := strings.CutPrefix(u, "file://")
	if !ok {
		return "", false
	}
	path := percentDecode(rest)
	if after, ok := strings.CutPrefix(path, "/"); ok && hasDrive(after) && hasDrive(root) {
		return after, true
	}
	return path, true
}

// percentDecode decodes %XX escapes and leaves anything malformed as it is.
func percentDecode(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	if out, err := url.PathUnescape(s); err == nil {
		return out
	}
	// A stray `%` must not hide the rest: decode what is well formed.
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			b.WriteByte(unhex(s[i+1])<<4 | unhex(s[i+2]))
			i += 2
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func unhex(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	}
	return c - 'A' + 10
}

// relative is a frame's file: repository-relative, or absolute for user code elsewhere (a
// workload script); ok is false for the runtime and installed libraries.
func relative(root, file string) (string, bool) {
	path := file
	if decoded, ok := fileURLPath(file, root); ok {
		path = decoded
	}
	if !strings.HasPrefix(path, "/") && !hasDrive(path) && !strings.Contains(path, `:\`) {
		rel := path
		for strings.HasPrefix(rel, "./") {
			rel = rel[2:]
		}
		// node:internal/..., <frozen ...>, ~
		if rel == "" || strings.HasPrefix(rel, "<") || strings.HasPrefix(rel, "~") || strings.Contains(rel, ":") {
			return "", false
		}
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil || !st.Mode().IsRegular() {
			return "", false
		}
		return strings.ReplaceAll(rel, `\`, "/"), true
	}
	// Installed libraries and runtimes: npm and Python packages, virtual environments, vendored
	// code, the Python standard library.
	for _, part := range strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' }) {
		switch part {
		case "node_modules", "site-packages", "dist-packages", ".venv", "venv", "vendor":
			return "", false
		}
	}
	if pythonRuntime(path) {
		return "", false
	}
	if rel, ok := stripRoot(root, path); ok {
		return strings.ReplaceAll(rel, `\`, "/"), true
	}
	return path, true
}

// stripRoot is path relative to root when it lies under it, compared by components.
func stripRoot(root, path string) (string, bool) {
	r := splitPath(root)
	p := splitPath(path)
	if len(p) < len(r) {
		return "", false
	}
	for i := range r {
		if r[i] != p[i] {
			return "", false
		}
	}
	if len(p) == len(r) {
		return "", false
	}
	return strings.Join(p[len(r):], "/"), true
}

func splitPath(p string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part != "." {
			out = append(out, part)
		}
	}
	return out
}

// pythonRuntime reports whether the path is inside a Python installation's library: a `lib` or
// `lib64` folder holding `python3` or `python3.N`.
func pythonRuntime(path string) bool {
	parts := strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' })
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] != "lib" && parts[i] != "lib64" {
			continue
		}
		v, ok := strings.CutPrefix(parts[i+1], "python3")
		if !ok {
			continue
		}
		if v == "" {
			return true
		}
		n, ok := strings.CutPrefix(v, ".")
		if ok && n != "" && allDigits(n) {
			return true
		}
	}
	return false
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// inRepo reports whether a frame file (a `relative` key) is inside the repository. A key that
// looks like a drive path is one only when it names a file under root: `relative` keeps
// `C:/src/a.mjs` for `/repo/C:/src/a.mjs` on Unix, while an unmatched `C:/Users/...` workload
// script stays out.
func inRepo(root, file string) bool {
	if strings.HasPrefix(file, "/") {
		return false
	}
	if !hasDrive(file) {
		return true
	}
	joined := filepath.Join(root, filepath.FromSlash(file))
	if _, ok := stripRoot(filepath.ToSlash(root), filepath.ToSlash(joined)); !ok {
		return false
	}
	st, err := os.Stat(joined)
	return err == nil && st.Mode().IsRegular()
}

// shellQuote writes a word so a shell reads it back as one argument.
func shellQuote(word string) string {
	if word == "" {
		return "''"
	}
	safe := true
	for _, c := range word {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			strings.ContainsRune("_@%+=:,./-", c)) {
			safe = false
			break
		}
	}
	if safe {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}
