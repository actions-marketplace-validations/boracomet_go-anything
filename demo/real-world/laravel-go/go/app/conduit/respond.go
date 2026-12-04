// Package conduit is what the handlers of the RealWorld (Conduit) API share: answers shaped as
// the Laravel original sends them (PHP's json_encode, Laravel's error bodies and headers), the JWT
// guard, a validator for the rules the original's form requests use, and its read queries.
package conduit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"go.laravel.com/web"
)

// answer is a response with the headers every Laravel answer of the original carries.
func answer(status int, contentType string, body []byte) *web.Response {
	h := http.Header{}
	h.Set("Content-Type", contentType)
	h.Set("Cache-Control", "no-cache, private")
	return &web.Response{Status: status, Header: h, Body: body}
}

// JSON answers v as Laravel's JsonResponse does: json_encode with no flags, so `/` is `\/` and
// every character outside ASCII is a `\uXXXX` escape.
func JSON(status int, v any) *web.Response {
	return answer(status, "application/json", PHPJSON(v))
}

// PHPJSON is json_encode($v) with no flags.
func PHPJSON(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	raw := bytes.TrimSuffix(b.Bytes(), []byte("\n"))
	var out bytes.Buffer
	for i := 0; i < len(raw); {
		r, size := utf8.DecodeRune(raw[i:])
		switch {
		case r == '/':
			out.WriteString(`\/`)
		case r == '\\' && i+5 < len(raw) && (string(raw[i:i+6]) == ` ` || string(raw[i:i+6]) == ` `):
			out.Write(raw[i : i+6])
			size = 6
		case r >= 0x10000:
			r -= 0x10000
			fmt.Fprintf(&out, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
		case r >= 0x80:
			fmt.Fprintf(&out, `\u%04x`, r)
		default:
			out.WriteByte(raw[i])
		}
		i += size
	}
	return out.Bytes()
}

// Message is Laravel's rendering of an HTTP exception for a client that wants JSON: the message,
// pretty-printed with unescaped slashes and Unicode.
func Message(status int, message string) *web.Response {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(message)
	return answer(status, "application/json", []byte("{\n    \"message\": "+strings.TrimSuffix(b.String(), "\n")+"\n}"))
}

// Unauthorized is an UnauthorizedHttpException with an empty challenge.
func Unauthorized(message string) *web.Response {
	res := Message(http.StatusUnauthorized, message)
	res.Header["Www-Authenticate"] = []string{""}
	return res
}

// ServerError is what Laravel shows for any other exception when APP_DEBUG is off.
func ServerError() *web.Response { return Message(http.StatusInternalServerError, "Server Error") }

// Forbidden is the policies' AccessDeniedHttpException.
func Forbidden() *web.Response { return Message(http.StatusForbidden, "Operation not permitted.") }

// HTML is a text/html answer with PHP's charset spelling.
func HTML(body string) *web.Response {
	return answer(http.StatusOK, "text/html; charset=UTF-8", []byte(body))
}

// CORS is the original's CORS middleware for api/*: config/cors.php allows the origins in
// CORS_ALLOWED_ORIGINS, unset, so every answer says the empty origin.
var CORS = web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
	res := next(r)
	if res.Header == nil {
		res.Header = http.Header{}
	}
	res.Header["Access-Control-Allow-Origin"] = []string{""}
	return res
})
