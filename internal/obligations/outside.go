package obligations

import (
	"slices"
	"sort"
	"strings"
)

// The calls a source file makes, with the function that makes each one: which functions an export
// reaches, and which of the calls change a file, use the network or start a program. It is
// rust-anything's `obligations::outside`; readts and readpy say what the file names, this says
// what it does to the world.

// Effect is what a call does outside the program.
type Effect int

const (
	// EffectFile: the call creates, changes or removes a file or a folder.
	EffectFile Effect = iota
	// EffectNetwork: the call opens a connection or sends a request.
	EffectNetwork
	// EffectProcess: the call starts a program or sends it a signal.
	EffectProcess
)

// Words is what one call of this kind does, for a report.
func (e Effect) Words() string {
	switch e {
	case EffectNetwork:
		return "uses the network"
	case EffectProcess:
		return "starts or signals a program"
	}
	return "changes a file"
}

// openMode is what a call's second argument says about how a file is opened.
type openMode struct {
	// computed: there is one and it is not written out.
	computed bool
	// written is the text of a literal one; "" when there is none.
	written string
}

// writes: a file opened this way can be written to. A mode nobody can read counts as writing.
func (m openMode) writes() bool { return m.computed || strings.ContainsAny(m.written, "wax+") }

// call is one call of a source file.
type call struct {
	// owner is the function that makes it, named as raise.Owner is.
	owner string
	line  int
	// target is what it calls, followed through the imports: `fs.rmSync`, `os.remove`. "" when
	// that is not known, or is something of this file.
	target string
	// names are the functions of this file it can run: the callee and any function handed over.
	names []string
	mode  openMode
}

// Outside is one call of the original whose effect a recording does not hold.
type Outside struct {
	// File is relative to the repository.
	File   string
	Owner  string
	Line   int
	Effect Effect
	// Call is what is called, followed through the imports (`fs.appendFileSync`).
	Call string
}

// reachedFrom are the functions of the file that the functions `from` run, themselves included.
func reachedFrom(calls []call, from []string) map[string]bool {
	edges := map[string][]string{}
	for _, c := range calls {
		edges[c.owner] = append(edges[c.owner], c.names...)
	}
	out := map[string]bool{}
	queue := slices.Clone(from)
	for _, f := range from {
		out[f] = true
	}
	for len(queue) > 0 {
		owner := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, name := range edges[owner] {
			if !out[name] {
				out[name] = true
				queue = append(queue, name)
			}
		}
	}
	return out
}

// outsideCalls are the calls with an effect made by the functions in reached, by owner and line.
func outsideCalls(file string, calls []call, reached map[string]bool, effect func(call) (Effect, bool)) []Outside {
	var out []Outside
	for _, c := range calls {
		if !reached[c.owner] || c.target == "" {
			continue
		}
		if e, ok := effect(c); ok {
			out = append(out, Outside{File: file, Owner: c.owner, Line: c.line, Effect: e, Call: c.target})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].Call < out[j].Call
	})
	return slices.Compact(out)
}

func startsWithAny(s string, heads ...string) bool {
	return slices.ContainsFunc(heads, func(h string) bool { return strings.HasPrefix(s, h) })
}

// cutLast splits at the last dot; the member is "" when there is none.
func cutLast(target string) (module, member string) {
	if i := strings.LastIndexByte(target, '.'); i >= 0 {
		return target[:i], target[i+1:]
	}
	return target, ""
}

// tsEffect is what a call of a TS/JS file does outside the program.
func tsEffect(c call) (Effect, bool) {
	module, member := cutLast(c.target)
	module = strings.TrimSuffix(strings.TrimSuffix(module, ".default"), ".promises")
	member = strings.TrimSuffix(member, "Sync")
	when := func(e Effect, ok bool) (Effect, bool) { return e, ok }
	switch module {
	case "fs", "fs/promises", "fs-extra", "graceful-fs":
		return when(EffectFile, startsWithAny(member, "write", "append", "rm", "unlink", "mkdir", "mkdtemp",
			"rename", "copyFile", "cp", "truncate", "ftruncate", "chmod", "fchmod", "lchmod", "chown", "fchown",
			"lchown", "symlink", "link", "utimes", "futimes", "lutimes", "createWriteStream", "output", "ensure",
			"remove", "move", "emptyDir") || member == "copy" || member == "open" && c.mode.writes())
	case "child_process":
		return when(EffectProcess, startsWithAny(member, "exec", "spawn", "fork"))
	case "execa", "cross-spawn":
		return EffectProcess, true
	case "http", "https", "http2":
		return when(EffectNetwork, slices.Contains([]string{"get", "request", "connect", "createServer"}, member))
	case "net", "tls":
		return when(EffectNetwork, slices.Contains([]string{"connect", "createConnection", "createServer"}, member))
	case "dgram":
		return when(EffectNetwork, member == "createSocket")
	case "axios", "node-fetch", "got", "undici":
		return EffectNetwork, true
	case "Bun":
		if member == "write" {
			return EffectFile, true
		}
		return when(EffectProcess, member == "spawn")
	case "Deno":
		switch {
		case startsWithAny(member, "write", "remove", "mkdir", "rename", "copyFile", "truncate", "makeTemp",
			"create", "symlink", "link", "chmod", "chown", "utime"), member == "open" && c.mode.writes():
			return EffectFile, true
		case startsWithAny(member, "connect", "listen", "serve"):
			return EffectNetwork, true
		}
		return when(EffectProcess, member == "Command" || member == "run" || member == "kill")
	case "process":
		return when(EffectProcess, member == "kill")
	case "navigator":
		return when(EffectNetwork, member == "sendBeacon")
	case "fetch", "XMLHttpRequest", "WebSocket", "EventSource":
		// The call of the thing itself, not of a method of it.
		return when(EffectNetwork, member == "")
	}
	return 0, false
}

var (
	osFileCalls = []string{"remove", "unlink", "rename", "renames", "replace", "mkdir", "makedirs", "rmdir",
		"removedirs", "symlink", "link", "truncate", "chmod", "chown", "utime", "mkfifo"}
	requestCalls = []string{"get", "post", "put", "patch", "delete", "head", "options", "request", "stream",
		"Session", "session", "Client", "AsyncClient", "ClientSession"}
	// pathWrites are the methods only a path has that change a file.
	pathWrites = []string{"write_text", "write_bytes"}
	// pathOnly are the ones other objects have too: they count on a `Path(...)` only.
	pathOnly = []string{"open", "touch", "unlink", "mkdir", "rmdir", "rename", "replace", "chmod", "symlink_to"}
)

// pyEffect is what a call of a Python file does outside the program.
func pyEffect(c call) (Effect, bool) {
	module, member := cutLast(c.target)
	if member == "" {
		module, member = "", module
	}
	when := func(e Effect, ok bool) (Effect, bool) { return e, ok }
	is := func(names ...string) bool { return slices.Contains(names, member) }
	switch module {
	case "", "io", "codecs", "gzip", "bz2", "lzma":
		return when(EffectFile, member == "open" && c.mode.writes())
	case "pathlib":
		if member == "open" {
			return when(EffectFile, c.mode.writes())
		}
		return when(EffectFile, is(pathWrites...) || is(pathOnly...))
	case "os":
		if is(osFileCalls...) {
			return EffectFile, true
		}
		return when(EffectProcess, is("system", "popen", "fork", "kill", "killpg") || startsWithAny(member, "exec", "spawn", "posix_spawn"))
	case "shutil":
		return when(EffectFile, startsWithAny(member, "copy") || is("move", "rmtree", "chown", "make_archive", "unpack_archive"))
	case "tempfile":
		return when(EffectFile, is("NamedTemporaryFile", "mkstemp", "mkdtemp", "TemporaryFile", "TemporaryDirectory"))
	case "subprocess":
		return when(EffectProcess, is("run", "call", "check_call", "check_output", "Popen", "getoutput", "getstatusoutput"))
	case "requests", "httpx", "aiohttp":
		return when(EffectNetwork, is(requestCalls...))
	case "urllib.request":
		return when(EffectNetwork, is("urlopen", "urlretrieve"))
	case "urllib3":
		return when(EffectNetwork, is("PoolManager", "request"))
	case "http.client":
		return when(EffectNetwork, startsWithAny(member, "HTTP"))
	case "socket":
		return when(EffectNetwork, is("socket", "create_connection", "create_server"))
	case "smtplib":
		return when(EffectNetwork, startsWithAny(member, "SMTP"))
	case "ftplib":
		return when(EffectNetwork, startsWithAny(member, "FTP"))
	}
	return 0, false
}
