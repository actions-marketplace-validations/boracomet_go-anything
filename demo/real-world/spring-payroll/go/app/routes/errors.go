package routes

import (
	"bytes"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// writeError is Spring Boot's error body (BasicErrorController, as JSON): a timestamp, the
// status, its reason phrase and the path as it was requested.
func writeError(w http.ResponseWriter, r *http.Request, status int) {
	switch status {
	case http.StatusUnsupportedMediaType:
		w.Header().Set("Accept", "application/json, application/*+json")
	case http.StatusNotFound:
		w.Header().Set("Vary", "Origin, Access-Control-Request-Method, Access-Control-Request-Headers")
	}
	path, _, _ := strings.Cut(r.RequestURI, "?")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	fmt.Fprintf(w, `{"timestamp":%s,"status":%d,"error":%s,"path":%s}`,
		strconv.Quote(time.Now().Format("2006-01-02T15:04:05.000-07:00")), status,
		strconv.Quote(http.StatusText(status)), jsonString(path))
}

func jsonString(s string) string {
	var b bytes.Buffer
	writeString(&b, &s)
	return b.String()
}

// unmatched answers what no route takes as it is: 405 with the allowed methods on a mapped
// path, Spring Boot's 404 everywhere else (unclean paths such as //employees included, which
// Spring does not redirect).
func unmatched(w http.ResponseWriter, r *http.Request) {
	path, _, _ := strings.Cut(r.RequestURI, "?")
	switch {
	case path == "/employees":
		w.Header().Set("Allow", "GET, HEAD, POST")
		writeError(w, r, http.StatusMethodNotAllowed)
	case strings.HasPrefix(path, "/employees/") && len(path) > len("/employees/") && !strings.Contains(path[len("/employees/"):], "/"):
		w.Header().Set("Allow", "GET, HEAD, PUT, DELETE")
		writeError(w, r, http.StatusMethodNotAllowed)
	default:
		writeError(w, r, http.StatusNotFound)
	}
}
