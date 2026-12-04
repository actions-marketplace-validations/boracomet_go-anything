package conduit

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/web"
)

type userKey struct{}

// UserID is the id the JWT of the request named, "" for an anonymous request.
func UserID(ctx context.Context) string {
	id, _ := ctx.Value(userKey{}).(string)
	return id
}

var tokenHeader = regexp.MustCompile(`^[Tt]oken ([!-~]*)$`)

// errNoUser is a token without user_id: the original's InvalidJwtException, which its middleware
// does not catch (a 500).
var errNoUser = fmt.Errorf("invalid jwt")

func authenticate(r *web.Request, next web.Next, required bool) *web.Response {
	header, present := r.Header["Authorization"]
	if !present {
		if required {
			return Unauthorized("invalid authorization token")
		}
		return next(r)
	}
	m := tokenHeader.FindStringSubmatch(strings.Join(header, ", "))
	if m == nil {
		return Unauthorized("invalid authorization token")
	}
	id, err := decode(m[1], config.From(r).App.Key, time.Now())
	if err == errNoUser {
		return ServerError()
	}
	if err != nil {
		return Unauthorized("invalid authorization token")
	}
	return next(r.WithContext(context.WithValue(r, userKey{}, id)))
}

// Authenticate is the original's Authenticate middleware: a request with no Authorization header
// is anonymous; one with a header must carry a valid token.
var Authenticate = web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response { return authenticate(r, next, false) })

// Guard is AuthenticateAndGuard: every request must carry a valid token.
var Guard = web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response { return authenticate(r, next, true) })

var b64 = base64.RawURLEncoding

// Token is firebase/php-jwt's encode of the original's payload: HS256, the key the APP_KEY
// string itself, an hour to live.
func Token(ctx context.Context, userID string) string {
	head := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"HS256"}`))
	payload, _ := json.Marshal(struct {
		Exp    int64  `json:"exp"`
		UserID string `json:"user_id"`
	}{time.Now().Unix() + 3600, userID})
	body := head + "." + b64.EncodeToString(payload)
	return body + "." + b64.EncodeToString(sign(body, config.From(ctx).App.Key))
}

func sign(data, key string) []byte {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

// decode is firebase/php-jwt's decode with an HS256 key: three segments, a header that names
// HS256, a matching signature, exp and nbf respected; the payload's user_id.
func decode(token, key string, now time.Time) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", fmt.Errorf("wrong number of segments")
	}
	var head struct {
		Alg *string `json:"alg"`
	}
	raw, err := b64.DecodeString(strings.TrimRight(parts[0], "="))
	if err != nil || json.Unmarshal(raw, &head) != nil || head.Alg == nil || *head.Alg != "HS256" {
		return "", fmt.Errorf("bad header")
	}
	payloadRaw, err := b64.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return "", err
	}
	var payload map[string]any
	if json.Unmarshal(payloadRaw, &payload) != nil || payload == nil {
		return "", fmt.Errorf("bad payload")
	}
	sig, err := b64.DecodeString(strings.TrimRight(parts[2], "="))
	if err != nil || !hmac.Equal(sig, sign(parts[0]+"."+parts[1], key)) {
		return "", fmt.Errorf("signature verification failed")
	}
	if nbf, ok := payload["nbf"].(float64); ok && nbf > float64(now.Unix()) {
		return "", fmt.Errorf("not yet valid")
	}
	if exp, ok := payload["exp"].(float64); ok && float64(now.Unix()) >= exp {
		return "", fmt.Errorf("expired")
	}
	id, ok := payload["user_id"]
	if !ok {
		return "", errNoUser
	}
	s, ok := id.(string)
	if !ok {
		return "", errNoUser
	}
	return s, nil
}
