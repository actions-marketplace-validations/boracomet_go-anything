package setup

import (
	"fmt"
	"os"
	"strings"

	"github.com/boracomet/go-anything/internal/jsonv"
)

// readJSONObject reads a settings file as an ordered JSON object: a missing or empty file is an
// empty object, a file that does not parse or is not an object is an error naming it.
func readJSONObject(path string) (jsonv.Value, error) {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return jsonv.Value{}, fmt.Errorf("reading %s: %w", path, err)
	}
	if strings.TrimSpace(string(data)) == "" {
		return jsonv.ObjectValue(), nil
	}
	doc, perr := jsonv.Parse(data)
	if perr != nil {
		return jsonv.Value{}, fmt.Errorf("%s is not valid JSON; fix it or add the server by hand", path)
	}
	if doc.Kind() != jsonv.Object {
		return jsonv.Value{}, fmt.Errorf("%s is not a JSON object; add the server by hand", path)
	}
	return doc, nil
}

// objectOf is the object under key, created empty (at the end) when absent; an error when the
// key holds something else.
func objectOf(obj jsonv.Value, key, where string) (jsonv.Value, error) {
	v, ok := obj.Get(key)
	if !ok {
		return jsonv.ObjectValue(), nil
	}
	if v.Kind() != jsonv.Object {
		return jsonv.Value{}, fmt.Errorf("`%s` in %s is not an object; add the server by hand", key, where)
	}
	return v, nil
}

// set returns obj with key set to v: in place when the key exists, at the end otherwise.
func set(obj jsonv.Value, key string, v jsonv.Value) jsonv.Value {
	members := append([]jsonv.Member(nil), obj.Members()...)
	for i := range members {
		if members[i].Key == key {
			members[i].Value = v
			return jsonv.ObjectValue(members...)
		}
	}
	return jsonv.ObjectValue(append(members, jsonv.Member{Key: key, Value: v})...)
}

// without returns obj with key removed.
func without(obj jsonv.Value, key string) (jsonv.Value, bool) {
	var members []jsonv.Member
	found := false
	for _, m := range obj.Members() {
		if m.Key == key {
			found = true
			continue
		}
		members = append(members, m)
	}
	return jsonv.ObjectValue(members...), found
}

func strings_(items ...string) jsonv.Value {
	values := make([]jsonv.Value, len(items))
	for i, s := range items {
		values[i] = jsonv.StringValue(s)
	}
	return jsonv.ArrayValue(values...)
}

// same compares two values as serde_json does for objects: key order does not matter.
func same(a, b jsonv.Value) bool {
	if a.Kind() != b.Kind() {
		return false
	}
	switch a.Kind() {
	case jsonv.Object:
		if len(a.Members()) != len(b.Members()) {
			return false
		}
		for _, m := range a.Members() {
			other, ok := b.Get(m.Key)
			if !ok || !same(m.Value, other) {
				return false
			}
		}
		return true
	case jsonv.Array:
		if len(a.Items()) != len(b.Items()) {
			return false
		}
		for i := range a.Items() {
			if !same(a.Items()[i], b.Items()[i]) {
				return false
			}
		}
		return true
	}
	return jsonv.Equal(a, b)
}

// pretty writes a value with two-space indentation, empty objects and arrays on one line, and a
// final newline: the way serde_json's pretty printer does, so a file written by either tool is
// written back the same way.
func pretty(v jsonv.Value) string {
	var b strings.Builder
	writePretty(&b, v, 0)
	b.WriteByte('\n')
	return b.String()
}

func writePretty(b *strings.Builder, v jsonv.Value, depth int) {
	indent := strings.Repeat("  ", depth+1)
	closing := strings.Repeat("  ", depth)
	switch v.Kind() {
	case jsonv.Object:
		if len(v.Members()) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		for i, m := range v.Members() {
			b.WriteString(indent)
			b.WriteString(jsonv.StringValue(m.Key).String())
			b.WriteString(": ")
			writePretty(b, m.Value, depth+1)
			if i < len(v.Members())-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(closing + "}")
	case jsonv.Array:
		if len(v.Items()) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		for i, item := range v.Items() {
			b.WriteString(indent)
			writePretty(b, item, depth+1)
			if i < len(v.Items())-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(closing + "]")
	default:
		b.WriteString(v.String())
	}
}

// updateEntry is the entry that goes in the agent's file, or removal. existing is what was
// there. It returns the servers object, the action, and whether anything is to be written.
func updateServers(servers jsonv.Value, remove bool, build func(existing jsonv.Value, had bool) jsonv.Value) (jsonv.Value, string) {
	if remove {
		out, found := without(servers, Name)
		if found {
			return out, "removed"
		}
		return servers, "absent"
	}
	existing, had := servers.Get(Name)
	entry := build(existing, had)
	if had && same(existing, entry) {
		return servers, "unchanged"
	}
	action := "added"
	if had {
		action = "updated"
	}
	return set(servers, Name, entry), action
}

// objectMembers is the existing entry as an object to start from: an entry that is not an
// object is replaced.
func objectMembers(existing jsonv.Value, had bool) jsonv.Value {
	if had && existing.Kind() == jsonv.Object {
		return existing
	}
	return jsonv.ObjectValue()
}

// jsonServer is the `mcpServers` entry of a JSON settings file (Claude Code, Cursor, Gemini CLI).
func jsonServer(a Agent, path string, run Launcher, opts Options, stdioType bool) (Change, error) {
	doc, err := readJSONObject(path)
	if err != nil {
		return Change{}, err
	}
	servers, err := objectOf(doc, "mcpServers", path)
	if err != nil {
		return Change{}, err
	}
	servers, action := updateServers(servers, opts.Remove, func(existing jsonv.Value, had bool) jsonv.Value {
		entry := objectMembers(existing, had)
		entry = set(entry, "command", jsonv.StringValue(run.Command))
		entry = set(entry, "args", strings_(run.Args...))
		if _, hasType := entry.Get("type"); stdioType || hasType {
			entry = set(entry, "type", jsonv.StringValue("stdio"))
		}
		if _, hasEnv := entry.Get("env"); stdioType && !hasEnv {
			entry = set(entry, "env", jsonv.ObjectValue())
		}
		entry, _ = without(entry, "url")
		return entry
	})
	return finish(a, path, action, pretty(set(doc, "mcpServers", servers)), opts)
}

// opencodeServers finds the map of servers in OpenCode's `mcp` object. Current OpenCode keeps
// them under `mcp.servers`; an `mcp` object that already lists servers by name (the shape older
// files use) is kept as it is, so the two shapes never end up mixed in one file. It returns the
// servers and a function that puts them back in `mcp`.
func opencodeServers(mcp jsonv.Value, path string) (jsonv.Value, func(jsonv.Value) jsonv.Value, error) {
	_, hasServers := mcp.Get("servers")
	if len(mcp.Members()) == 0 || hasServers {
		servers, err := objectOf(mcp, "servers", path)
		if err != nil {
			return jsonv.Value{}, nil, fmt.Errorf("`mcp.servers` in %s is not an object; add the server by hand", path)
		}
		return servers, func(s jsonv.Value) jsonv.Value { return set(mcp, "servers", s) }, nil
	}
	return mcp, func(s jsonv.Value) jsonv.Value { return s }, nil
}

// opencodeServer is `mcp.servers.go-anything` in OpenCode's opencode.json: a local server whose
// `command` is the whole argv, so the executable and `mcp` go in one array.
func opencodeServer(a Agent, path string, run Launcher, opts Options) (Change, error) {
	doc, err := readJSONObject(path)
	if err != nil {
		return Change{}, err
	}
	mcp, err := objectOf(doc, "mcp", path)
	if err != nil {
		return Change{}, err
	}
	servers, put, err := opencodeServers(mcp, path)
	if err != nil {
		return Change{}, err
	}
	servers, action := updateServers(servers, opts.Remove, func(existing jsonv.Value, had bool) jsonv.Value {
		entry := objectMembers(existing, had)
		entry = set(entry, "type", jsonv.StringValue("local"))
		entry = set(entry, "command", strings_(append([]string{run.Command}, run.Args...)...))
		// OpenCode keeps a server out of the way with `disabled`, and older files wrote the
		// opposite `enabled`: setting one up means neither key.
		for _, key := range []string{"disabled", "enabled", "url"} {
			entry, _ = without(entry, key)
		}
		return entry
	})
	return finish(a, path, action, pretty(set(doc, "mcp", put(servers))), opts)
}
