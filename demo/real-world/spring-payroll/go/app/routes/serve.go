package routes

import (
	"net/http"
	"path"
)

// Unmatched answers every request no route of Register takes as it is, including the ones
// http.ServeMux would redirect on its own (`//x` to `/x`, `/tree` to `/tree/`), which Spring answers
// without a redirect. While it is nil, the front door hands those requests to the original jar,
// and once lifted they get Go's 404: set it, in Register, to what the jar answers them (Spring
// Boot's 404 or its error body) once every route is ported.
var Unmatched http.Handler

// Matches says whether one of mux's patterns takes the request as it is: a path the mux would not
// clean or complete with a slash and redirect.
func Matches(mux *http.ServeMux, r *http.Request) bool {
	_, pattern := mux.Handler(r)
	if pattern == "" {
		return false
	}
	if r.Method != http.MethodConnect && cleanPath(r.URL.Path) != r.URL.Path {
		return false
	}
	// The mux redirects /tree to /tree/ and names /tree/ as the pattern.
	return pattern != r.URL.Path+"/"
}

// Handler serves mux for the requests it matches and Unmatched (Go's 404 while it is nil) for
// the rest.
func Handler(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case Matches(mux, r):
			mux.ServeHTTP(w, r)
		case Unmatched != nil:
			Unmatched.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}

// cleanPath is the path http.ServeMux serves a request under: rooted, without . and ..
// segments or doubled slashes, keeping a trailing slash.
func cleanPath(p string) string {
	if p == "" {
		return "/"
	}
	if p[0] != '/' {
		p = "/" + p
	}
	np := path.Clean(p)
	if p[len(p)-1] == '/' && np != "/" {
		if len(p) == len(np)+1 && p[:len(np)] == np {
			return p
		}
		np += "/"
	}
	return np
}
