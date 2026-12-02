package goany

import (
	"fmt"
	"sync"
)

// Objects: a port module with classes keeps their instances here, in Go, and hands the caller's
// wrapper a handle for each (docs/wire.md). The wrapper sends the handle back with every method
// call and releases it when the caller's object is collected.

// Method is one method of a class as the dispatcher calls it, on the object a handle names.
type Method func(object any, a *Args) Answer

// Class is one class of a port module: its constructor and its methods, by the original's
// names.
type Class struct {
	New     func(a *Args) (any, error)
	Methods map[string]Method
}

type held struct {
	class string
	value any
}

var objects = struct {
	sync.Mutex
	next int64
	live map[int64]held
}{live: map[int64]held{}}

// Live is how many objects are held: constructed and not released.
func Live() int {
	objects.Lock()
	defer objects.Unlock()
	return len(objects.live)
}

func hold(class string, v any) int64 {
	objects.Lock()
	defer objects.Unlock()
	objects.next++
	objects.live[objects.next] = held{class, v}
	return objects.next
}

func lookup(handle int64) (held, bool) {
	objects.Lock()
	defer objects.Unlock()
	h, ok := objects.live[handle]
	return h, ok
}

func release(handle int64) {
	objects.Lock()
	defer objects.Unlock()
	delete(objects.live, handle)
}

func encodeAnswer(ans Answer) []byte {
	var members []Member
	if ans.err != nil {
		members = append(members, Member{"error", Str(ans.err.Error())})
	} else {
		members = append(members, Member{"ok", ans.ok})
	}
	if ans.after != nil {
		members = append(members, Member{"args_after", Object(ans.after...)})
	}
	if ans.stdout != "" {
		members = append(members, Member{"stdout", Str(ans.stdout)})
	}
	return Object(members...).Append(nil)
}

func panicAnswer(format string, a ...any) []byte {
	return Object(Member{"panic", Str(fmt.Sprintf(format, a...))}).Append(nil)
}

func argsOf(req Value) *Args {
	args := &Args{}
	if v, ok := req.Get("args"); ok {
		args.Positional = v.Items()
	}
	if v, ok := req.Get("kwargs"); ok {
		args.Keywords = v.Members()
	}
	return args
}

func handleOf(v Value) (int64, bool) {
	n, ok := v.AsInt()
	return n, ok && n > 0
}

// ServeAll answers one request of the C ABI for a port module with classes:
//
//	{"fn", "args", "kwargs"}                       a function, as Serve answers it
//	{"new": class, "args", "kwargs"}               {"handle": n}, or {"error"} / {"panic"}
//	{"class", "method", "handle": n, "args", ...}  {"ok"}, or {"error"} / {"panic"}
//	{"release": n}                                 {"ok": null}: the object is dropped
//	{"live": true}                                 {"ok": count of objects held}
func ServeAll(request []byte, funcs map[string]Func, classes map[string]Class) (answer []byte) {
	defer func() {
		if r := recover(); r != nil {
			answer = panicAnswer("%v", r)
		}
	}()
	req, err := Parse(request)
	if err != nil || req.kind != KindObject {
		return panicAnswer("go-anything: a request is a JSON object: %v", err)
	}
	if _, ok := req.Get("fn"); ok {
		return Serve(request, funcs)
	}
	if v, ok := req.Get("new"); ok {
		name, _ := v.AsString()
		c, ok := classes[name]
		if !ok {
			return panicAnswer("go-anything: no class %q in this port module", name)
		}
		obj, err := c.New(argsOf(req))
		if err != nil {
			return Object(Member{"error", Str(err.Error())}).Append(nil)
		}
		return Object(Member{"handle", Int(hold(name, obj))}).Append(nil)
	}
	if v, ok := req.Get("method"); ok {
		name, _ := v.AsString()
		classV, _ := req.Get("class")
		className, _ := classV.AsString()
		hv, _ := req.Get("handle")
		handle, ok := handleOf(hv)
		if !ok {
			return panicAnswer("go-anything: %s.%s needs the handle of an object", className, name)
		}
		obj, ok := lookup(handle)
		if !ok {
			return panicAnswer("go-anything: no %s object %d: it was released, or never made", className, handle)
		}
		if obj.class != className {
			return panicAnswer("go-anything: object %d is a %s, not a %s", handle, obj.class, className)
		}
		m, ok := classes[className].Methods[name]
		if !ok {
			return panicAnswer("go-anything: class %s has no method %q in this port module", className, name)
		}
		return encodeAnswer(m(obj.value, argsOf(req)))
	}
	if v, ok := req.Get("release"); ok {
		if handle, ok := handleOf(v); ok {
			release(handle)
		}
		return Object(Member{"ok", Null()}).Append(nil)
	}
	if _, ok := req.Get("live"); ok {
		return Object(Member{"ok", Int(int64(Live()))}).Append(nil)
	}
	return panicAnswer("go-anything: a request names a function (fn), a class to make (new), a method, or a handle to release")
}
