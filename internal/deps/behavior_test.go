package deps_test

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"flag"
	htmltemplate "html/template"
	"io"
	"log/slog"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	texttemplate "text/template"
	"time"
	"unicode/utf8"
)

// These tests demonstrate Go standard-library behaviors referenced by `evidence = "run"`
// entries in internal/deps/catalog/{npm,pypi}.toml. Every test uses stdlib only and runs fast.

func TestBehaviorHTTPNon2xxNotError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "missing", http.StatusNotFound)
	}))
	defer srv.Close()

	resp, err := srv.Client().Get(srv.URL)
	if err != nil {
		t.Fatalf("expected err == nil on HTTP 404, got %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestBehaviorHTTPClientZeroTimeout(t *testing.T) {
	if http.DefaultClient.Timeout != 0 {
		t.Fatalf("http.DefaultClient.Timeout = %v, want 0 (no timeout)", http.DefaultClient.Timeout)
	}
	var c http.Client
	if c.Timeout != 0 {
		t.Fatalf("zero-value http.Client.Timeout = %v, want 0", c.Timeout)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBehaviorHTTPRedirectHeaders(t *testing.T) {
	var gotAuth, gotCookie string
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Host {
			case "origin.example":
				return &http.Response{
					StatusCode: http.StatusFound,
					Header:     http.Header{"Location": []string{"http://other.example/target"}},
					Body:       io.NopCloser(strings.NewReader("")),
					Request:    r,
				}, nil
			case "other.example":
				gotAuth = r.Header.Get("Authorization")
				gotCookie = r.Header.Get("Cookie")
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{},
					Body:       io.NopCloser(strings.NewReader("ok")),
					Request:    r,
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusFound,
					Header:     http.Header{"Location": []string{"http://loop.example/next"}},
					Body:       io.NopCloser(strings.NewReader("")),
					Request:    r,
				}, nil
			}
		}),
	}

	req, err := http.NewRequest(http.MethodGet, "http://origin.example/start", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("Cookie", "sid=abc")

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if gotAuth != "" {
		t.Fatalf("expected Authorization to be stripped on cross-domain redirect, got %q", gotAuth)
	}
	if gotCookie != "" {
		t.Fatalf("expected Cookie to be stripped on cross-domain redirect, got %q", gotCookie)
	}

	// Default redirect limit is 10.
	_, err = client.Get("http://loop.example/start")
	if err == nil || !strings.Contains(err.Error(), "stopped after 10 redirects") {
		t.Fatalf("expected stop after 10 redirects, got err=%v", err)
	}
}

func TestBehaviorHTTPCookiesDisabledByDefault(t *testing.T) {
	if http.DefaultClient.Jar != nil {
		t.Fatalf("expected http.DefaultClient.Jar == nil")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/set" {
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "ok", Path: "/"})
			return
		}
		c, err := r.Cookie("session")
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, c.Value)
	}))
	defer srv.Close()

	// Without a Jar, cookie is not sent back.
	noJar := srv.Client()
	r1, err := noJar.Get(srv.URL + "/set")
	if err != nil {
		t.Fatal(err)
	}
	r1.Body.Close()
	r2, err := noJar.Get(srv.URL + "/check")
	if err != nil {
		t.Fatal(err)
	}
	r2.Body.Close()
	if r2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("without Jar: status = %d, want 401", r2.StatusCode)
	}

	// With a Jar, cookie is stored and resent.
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	withJar := srv.Client()
	withJar.Jar = jar
	r3, err := withJar.Get(srv.URL + "/set")
	if err != nil {
		t.Fatal(err)
	}
	r3.Body.Close()
	r4, err := withJar.Get(srv.URL + "/check")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(r4.Body)
	r4.Body.Close()
	if r4.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Fatalf("with Jar: status=%d body=%q, want 200 ok", r4.StatusCode, body)
	}
}

func TestBehaviorHTTPMuxMethodAndPath(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /items/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.PathValue("id"))
	})

	// Matching method and wildcard.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/items/42", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "42" {
		t.Fatalf("GET /items/42 -> %d %q, want 200 42", rec.Code, rec.Body.String())
	}

	// OPTIONS preflight is rejected with 405 unless explicitly registered.
	recOpt := httptest.NewRecorder()
	mux.ServeHTTP(recOpt, httptest.NewRequest(http.MethodOptions, "/items/42", nil))
	if recOpt.Code != http.StatusMethodNotAllowed {
		t.Fatalf("OPTIONS /items/42 -> %d, want 405", recOpt.Code)
	}

	// Ambiguous overlapping patterns panic at registration time.
	panicked := false
	func() {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		m := http.NewServeMux()
		m.HandleFunc("/a/{x}", func(http.ResponseWriter, *http.Request) {})
		m.HandleFunc("/{y}/b", func(http.ResponseWriter, *http.Request) {})
	}()
	if !panicked {
		t.Fatal("expected ServeMux to panic on ambiguous patterns /a/{x} and /{y}/b")
	}
}

func TestBehaviorHTTPMaxBytesAndMultipart(t *testing.T) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("upload", "big.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(bytes.Repeat([]byte("a"), 2048))
	mw.Close()

	// Without MaxBytesReader, ParseMultipartForm(64) still accepts the 2048-byte body (spilling to temp files).
	reqUnbounded := httptest.NewRequest(http.MethodPost, "/up", bytes.NewReader(body.Bytes()))
	reqUnbounded.Header.Set("Content-Type", mw.FormDataContentType())
	if err := reqUnbounded.ParseMultipartForm(64); err != nil {
		t.Fatalf("expected unbounded ParseMultipartForm to succeed, got %v", err)
	}
	_ = reqUnbounded.MultipartForm.RemoveAll()

	// With MaxBytesReader, the oversized upload is rejected.
	reqBounded := httptest.NewRequest(http.MethodPost, "/up", bytes.NewReader(body.Bytes()))
	reqBounded.Header.Set("Content-Type", mw.FormDataContentType())
	reqBounded.Body = http.MaxBytesReader(httptest.NewRecorder(), reqBounded.Body, 512)
	if err := reqBounded.ParseMultipartForm(64); err == nil {
		t.Fatal("expected ParseMultipartForm with MaxBytesReader(512) to fail on 2048-byte upload")
	}
}

func TestBehaviorJSONMapKeyOrderSorted(t *testing.T) {
	m := map[string]int{"z": 1, "a": 2, "m": 3}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"a":2,"m":3,"z":1}` {
		t.Fatalf("json.Marshal(map) = %s, want sorted keys", data)
	}
}

func TestBehaviorJSONHTMLEscaping(t *testing.T) {
	in := map[string]string{"html": "<b>a & b</b>"}
	escaped, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if string(escaped) != `{"html":"\u003cb\u003ea \u0026 b\u003c/b\u003e"}` {
		t.Fatalf("default json.Marshal = %s, want HTML-escaped", escaped)
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(in); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(buf.String()) != `{"html":"<b>a & b</b>"}` {
		t.Fatalf("SetEscapeHTML(false) = %s", buf.String())
	}
}

func TestBehaviorJSONLargeIntAsFloat64(t *testing.T) {
	raw := `{"id": 9007199254740993}` // 2^53 + 1

	var asAny map[string]any
	if err := json.Unmarshal([]byte(raw), &asAny); err != nil {
		t.Fatal(err)
	}
	f, ok := asAny["id"].(float64)
	if !ok {
		t.Fatalf("expected float64, got %T", asAny["id"])
	}
	if int64(f) == 9007199254740993 {
		t.Fatalf("expected precision loss in float64 for 2^53+1, got exact %d", int64(f))
	}

	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var withNum map[string]any
	if err := dec.Decode(&withNum); err != nil {
		t.Fatal(err)
	}
	n, err := withNum["id"].(json.Number).Int64()
	if err != nil || n != 9007199254740993 {
		t.Fatalf("UseNumber Int64 = %d (err=%v), want 9007199254740993", n, err)
	}
}

func TestBehaviorJSONNilSliceVsEmptySlice(t *testing.T) {
	var nilSlice []string
	emptySlice := []string{}

	bNil, err := json.Marshal(nilSlice)
	if err != nil {
		t.Fatal(err)
	}
	bEmpty, err := json.Marshal(emptySlice)
	if err != nil {
		t.Fatal(err)
	}
	if string(bNil) != "null" || string(bEmpty) != "[]" {
		t.Fatalf("nil=%s empty=%s, want null and []", bNil, bEmpty)
	}
}

func TestBehaviorJSONUnknownFieldsIgnored(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
	}
	raw := `{"name":"alice","extra":123}`

	var p payload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatalf("default Unmarshal should ignore unknown fields, got %v", err)
	}

	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err == nil {
		t.Fatal("DisallowUnknownFields should reject unknown field 'extra'")
	}
}

func TestBehaviorTimeReferenceLayout(t *testing.T) {
	got, err := time.Parse("2006-01-02 15:04:05", "2025-07-04 09:30:00")
	if err != nil {
		t.Fatal(err)
	}
	if got.Year() != 2025 || got.Month() != time.July || got.Day() != 4 || got.Hour() != 9 || got.Minute() != 30 {
		t.Fatalf("unexpected parsed time: %v", got)
	}
	// Passing a strftime pattern does not parse ISO dates.
	if _, err := time.Parse("%Y-%m-%d", "2025-07-04"); err == nil {
		t.Fatalf("expected strftime layout %q to fail in time.Parse", "%Y-%m-%d")
	}
}

func TestBehaviorTimeAddDateOverflow(t *testing.T) {
	jan31 := time.Date(2025, time.January, 31, 0, 0, 0, 0, time.UTC)
	got := jan31.AddDate(0, 1, 0)
	// Go normalizes Feb 31 (2025 is non-leap, 28 days) to March 3.
	if got.Month() != time.March || got.Day() != 3 {
		t.Fatalf("Jan 31 + 1 month = %s, want 2025-03-03", got.Format("2006-01-02"))
	}
}

func TestBehaviorCSVQuotingAndCRLF(t *testing.T) {
	// Default Writer uses LF, not CRLF, and only quotes fields containing delimiters/quotes/newlines.
	var lf bytes.Buffer
	w := csv.NewWriter(&lf)
	_ = w.Write([]string{"plain", "a,b", `say "hi"`})
	w.Flush()
	if lf.String() != "plain,\"a,b\",\"say \"\"hi\"\"\"\n" {
		t.Fatalf("default csv output = %q", lf.String())
	}

	var crlf bytes.Buffer
	w2 := csv.NewWriter(&crlf)
	w2.UseCRLF = true
	_ = w2.Write([]string{"a", "b"})
	w2.Flush()
	if crlf.String() != "a,b\r\n" {
		t.Fatalf("UseCRLF output = %q, want a,b\\r\\n", crlf.String())
	}

	// Reader rejects ragged rows by default unless FieldsPerRecord = -1.
	ragged := "a,b\n1\n"
	if _, err := csv.NewReader(strings.NewReader(ragged)).ReadAll(); !errors.Is(err, csv.ErrFieldCount) {
		t.Fatalf("expected csv.ErrFieldCount on ragged rows, got %v", err)
	}
	r := csv.NewReader(strings.NewReader(ragged))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("FieldsPerRecord=-1: rows=%v err=%v", rows, err)
	}
}

func TestBehaviorURLValuesOrderAndSpace(t *testing.T) {
	v := url.Values{}
	v.Set("z", "hello world")
	v.Set("a", "1")
	got := v.Encode()
	if got != "a=1&z=hello+world" {
		t.Fatalf("url.Values.Encode = %q, want a=1&z=hello+world", got)
	}
}

func TestBehaviorStringLenBytesNotChars(t *testing.T) {
	s := "café🚀"
	if len(s) != 9 {
		t.Fatalf("len(%q) = %d bytes, want 9", s, len(s))
	}
	if utf8.RuneCountInString(s) != 5 {
		t.Fatalf("RuneCountInString(%q) = %d, want 5", s, utf8.RuneCountInString(s))
	}
}

func TestBehaviorMathRoundHalfAwayFromZero(t *testing.T) {
	if got := math.Round(2.5); got != 3 {
		t.Fatalf("math.Round(2.5) = %v, want 3", got)
	}
	if got := math.Round(-2.5); got != -3 {
		t.Fatalf("math.Round(-2.5) = %v, want -3", got)
	}
	if got := math.RoundToEven(2.5); got != 2 {
		t.Fatalf("math.RoundToEven(2.5) = %v, want 2", got)
	}
}

func TestBehaviorStrconvFormatFloatTieToEven(t *testing.T) {
	// 0.25 and 0.75 are exact in binary float64; rounding to 1 decimal place hits an exact tie.
	if got := strconv.FormatFloat(0.25, 'f', 1, 64); got != "0.2" {
		t.Fatalf("FormatFloat(0.25, 1) = %q, want 0.2 (tie to even)", got)
	}
	if got := strconv.FormatFloat(0.75, 'f', 1, 64); got != "0.8" {
		t.Fatalf("FormatFloat(0.75, 1) = %q, want 0.8 (tie to even)", got)
	}
}

func TestBehaviorSortSliceNotStable(t *testing.T) {
	type item struct {
		key int
		id  int
	}
	// Construct enough equal-key elements interleaved with distinct keys so pdqsort reorders equal keys.
	makeInput := func() []item {
		out := make([]item, 40)
		for i := range out {
			out[i] = item{key: i % 3, id: i}
		}
		return out
	}

	unstable := makeInput()
	sort.Slice(unstable, func(i, j int) bool { return unstable[i].key < unstable[j].key })

	reordered := false
	for i := 1; i < len(unstable); i++ {
		if unstable[i].key == unstable[i-1].key && unstable[i].id < unstable[i-1].id {
			reordered = true
			break
		}
	}
	if !reordered {
		t.Fatal("expected sort.Slice to reorder equal-key elements in 40-item input")
	}

	stable := makeInput()
	sort.SliceStable(stable, func(i, j int) bool { return stable[i].key < stable[j].key })
	for i := 1; i < len(stable); i++ {
		if stable[i].key == stable[i-1].key && stable[i].id < stable[i-1].id {
			t.Fatalf("sort.SliceStable did not preserve order at index %d", i)
		}
	}
}

func TestBehaviorRegexpNoLookbehindOrBackref(t *testing.T) {
	for _, pat := range []string{`foo(?=bar)`, `(?<=foo)bar`, `(\w+)\s+\1`} {
		if _, err := regexp.Compile(pat); err == nil {
			t.Fatalf("expected RE2 to reject %q, but it compiled", pat)
		}
	}
}

func TestBehaviorRegexpASCIIWordDigits(t *testing.T) {
	// Arabic-Indic digit '٣' (U+0663) and Latin letter 'é' (U+00E9).
	if regexp.MustCompile(`^\d$`).MatchString("٣") {
		t.Fatal(`expected \d not to match Unicode digit '٣' in Go regexp`)
	}
	if !regexp.MustCompile(`^\p{Nd}$`).MatchString("٣") {
		t.Fatal(`expected \p{Nd} to match Unicode digit '٣'`)
	}
	if regexp.MustCompile(`^\w+$`).MatchString("café") {
		t.Fatal(`expected \w+ not to match 'é' in Go regexp`)
	}
}

func TestBehaviorFilepathGlobNoDoublestar(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(nested, "x.txt")
	if err := os.WriteFile(file, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	// filepath.Glob treats '**' as a single-directory '*' wildcard, not recursive traversal.
	matches, err := filepath.Glob(filepath.Join(dir, "**", "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("expected filepath.Glob with ** not to match nested a/b/x.txt, got %v", matches)
	}
}

func TestBehaviorHTMLTemplateAutoEscape(t *testing.T) {
	const src = `<p>{{.}}</p>`
	const payload = `<script>alert(1)</script>`

	var htmlOut bytes.Buffer
	if err := htmltemplate.Must(htmltemplate.New("t").Parse(src)).Execute(&htmlOut, payload); err != nil {
		t.Fatal(err)
	}
	if htmlOut.String() != `<p>&lt;script&gt;alert(1)&lt;/script&gt;</p>` {
		t.Fatalf("html/template output = %q", htmlOut.String())
	}

	var textOut bytes.Buffer
	if err := texttemplate.Must(texttemplate.New("t").Parse(src)).Execute(&textOut, payload); err != nil {
		t.Fatal(err)
	}
	if textOut.String() != `<p><script>alert(1)</script></p>` {
		t.Fatalf("text/template output = %q", textOut.String())
	}
}

func TestBehaviorXMLElementTags(t *testing.T) {
	type item struct {
		XMLName xml.Name `xml:"item"`
		ID      string   `xml:"id,attr"`
		Text    string   `xml:",chardata"`
	}
	var got item
	if err := xml.Unmarshal([]byte(`<item id="7">hello</item>`), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != "7" || got.Text != "hello" {
		t.Fatalf("got %+v, want ID=7 Text=hello", got)
	}
	// Without ",attr", an attribute is ignored by a plain element field.
	type noAttr struct {
		ID string `xml:"id"`
	}
	var missed noAttr
	if err := xml.Unmarshal([]byte(`<item id="7">hello</item>`), &missed); err != nil {
		t.Fatal(err)
	}
	if missed.ID != "" {
		t.Fatalf("expected plain tag without ,attr to ignore attribute, got %q", missed.ID)
	}
}

func TestBehaviorOSLookupEnvEmptyVsUnset(t *testing.T) {
	const unsetKey = "GO_ANYTHING_DEPS_TEST_UNSET"
	const emptyKey = "GO_ANYTHING_DEPS_TEST_EMPTY"
	_ = os.Unsetenv(unsetKey)
	t.Setenv(emptyKey, "")

	if os.Getenv(unsetKey) != "" || os.Getenv(emptyKey) != "" {
		t.Fatal("expected os.Getenv to return empty string for both unset and empty")
	}
	if _, ok := os.LookupEnv(unsetKey); ok {
		t.Fatal("expected LookupEnv(unset) to report ok=false")
	}
	if v, ok := os.LookupEnv(emptyKey); !ok || v != "" {
		t.Fatalf("expected LookupEnv(empty) to report (\"\", true), got (%q, %v)", v, ok)
	}
}

func TestBehaviorSlogDefaultLevelInfo(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	logger.Debug("hidden")
	logger.Info("shown")

	out := buf.String()
	if strings.Contains(out, "hidden") {
		t.Fatalf("expected Debug message to be dropped at default LevelInfo, got %s", out)
	}
	if !strings.Contains(out, "shown") {
		t.Fatalf("expected Info message to be logged, got %s", out)
	}
}

func TestBehaviorFlagStopsAtFirstNonFlag(t *testing.T) {
	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	verbose := fs.Bool("v", false, "verbose")
	if err := fs.Parse([]string{"posarg", "-v"}); err != nil {
		t.Fatal(err)
	}
	if *verbose {
		t.Fatal("expected flag.FlagSet to stop before -v after positional arg")
	}
	if args := fs.Args(); len(args) != 2 || args[0] != "posarg" || args[1] != "-v" {
		t.Fatalf("unexpected remaining args: %v", args)
	}
}

func TestBehaviorBufioScanner64KLimit(t *testing.T) {
	longLine := strings.Repeat("x", bufio.MaxScanTokenSize+1) + "\n"
	sc := bufio.NewScanner(strings.NewReader(longLine))
	if sc.Scan() {
		t.Fatal("expected Scanner.Scan to fail on line > 64 KiB with default buffer")
	}
	if !errors.Is(sc.Err(), bufio.ErrTooLong) {
		t.Fatalf("expected bufio.ErrTooLong, got %v", sc.Err())
	}

	sc2 := bufio.NewScanner(strings.NewReader(longLine))
	sc2.Buffer(make([]byte, 4096), bufio.MaxScanTokenSize*2)
	if !sc2.Scan() || sc2.Err() != nil {
		t.Fatalf("expected Scanner with raised Buffer to succeed, err=%v", sc2.Err())
	}
}

func TestBehaviorSQLNullStringScan(t *testing.T) {
	var ns sql.NullString
	if err := ns.Scan(nil); err != nil {
		t.Fatalf("sql.NullString.Scan(nil) failed: %v", err)
	}
	if ns.Valid || ns.String != "" {
		t.Fatalf("expected Valid=false String=\"\", got %+v", ns)
	}
	if err := ns.Scan("alice"); err != nil {
		t.Fatalf("sql.NullString.Scan(\"alice\") failed: %v", err)
	}
	if !ns.Valid || ns.String != "alice" {
		t.Fatalf("expected Valid=true String=\"alice\", got %+v", ns)
	}
}
