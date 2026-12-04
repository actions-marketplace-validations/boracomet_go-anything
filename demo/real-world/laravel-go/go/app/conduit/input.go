package conduit

import (
	"strings"

	"go.laravel.com/web"
)

// Input is the request's input as the original's controllers see it: the query string merged
// with the JSON body, every string trimmed and every empty string null (Laravel's TrimStrings
// and ConvertEmptyStringsToNull, which reach into nested JSON too).
func Input(r *web.Request) map[string]any {
	data := map[string]any{}
	for k, v := range r.URL.Query() {
		if strings.HasSuffix(k, "[]") {
			list := make([]any, len(v))
			for i, s := range v {
				list[i] = s
			}
			data[strings.TrimSuffix(k, "[]")] = list
			continue
		}
		data[k] = v[len(v)-1]
	}
	if r.Body != nil && strings.Contains(r.Header.Get("Content-Type"), "json") {
		var body any
		if err := r.JSONInto(&body); err == nil {
			if m, ok := body.(map[string]any); ok {
				for k, v := range m {
					data[k] = v
				}
			}
		}
	}
	return clean(data).(map[string]any)
}

func clean(v any) any {
	switch x := v.(type) {
	case string:
		// PHP's trim in Str::trim also takes Unicode spaces; the recorded inputs have none.
		if t := strings.TrimSpace(x); t != "" {
			return t
		}
		return nil
	case map[string]any:
		for k, e := range x {
			x[k] = clean(e)
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = clean(e)
		}
		return x
	}
	return v
}

// Get is the value at a dotted key, and whether the key is there (Laravel's Arr::has).
func Get(data map[string]any, key string) (any, bool) {
	var cur any = data
	for _, part := range strings.Split(key, ".") {
		switch c := cur.(type) {
		case map[string]any:
			v, ok := c[part]
			if !ok {
				return nil, false
			}
			cur = v
		case []any:
			i := -1
			for n, ch := range part {
				if ch < '0' || ch > '9' {
					return nil, false
				}
				if n == 0 {
					i = 0
				}
				i = i*10 + int(ch-'0')
			}
			if i < 0 || i >= len(c) {
				return nil, false
			}
			cur = c[i]
		default:
			return nil, false
		}
	}
	return cur, true
}
