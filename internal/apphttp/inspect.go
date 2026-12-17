package apphttp

// Offline HTTP capture inspector, ported from rust-anything's src/app_inspect.rs (MIT).
// Reads trace.jsonl without contacting any server, never echoes arbitrary trace fields,
// never follows symlinks, and never reads saved fixture payloads without explicit opt-in.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/app"
)

// InspectFilter configures `app inspect`.
type InspectFilter struct {
	Method   string
	Status   *int
	MinMS    uint64
	Limit    int
	ShowCase *int
}

// InspectRow is one validated trace.jsonl exchange row.
type InspectRow struct {
	Index         int     `json:"index"`
	Method        string  `json:"method"`
	Status        *int    `json:"status"`
	ElapsedMS     uint64  `json:"elapsed_ms"`
	RequestBytes  int     `json:"request_bytes"`
	ResponseBytes *int    `json:"response_bytes"`
	Result        string  `json:"result"`
	Case          *string `json:"case,omitempty"`
}

// InspectPayload is the plaintext fixture TOML and response body of one explicitly requested case.
type InspectPayload struct {
	FixtureTOML  string `json:"fixture_toml"`
	ResponseBody string `json:"response_body"`
}

// InspectReport summarizes an offline capture inspection.
type InspectReport struct {
	Total     int             `json:"total"`
	Selected  int             `json:"selected"`
	Statuses  map[int]int     `json:"statuses"`
	Outcomes  map[string]int  `json:"outcomes"`
	SlowestMS *uint64         `json:"slowest_ms"`
	Rows      []InspectRow    `json:"rows"`
	Payload   *InspectPayload `json:"payload,omitempty"`
}

func validInspectMethod(s string) bool {
	switch s {
	case "GET", "POST", "PATCH", "PUT", "DELETE", "OPTIONS", "HEAD", "OTHER":
		return true
	default:
		return false
	}
}

func validInspectResult(s string) bool {
	switch s {
	case "metadata", "upstream_error", "saved", "sensitive", "unsupported_method", "ambiguous_header", "opaque_payload":
		return true
	default:
		return false
	}
}

// openCaptureFile walks relative path components under root, refusing any symlink along the path
// and requiring the target to be a regular file.
func openCaptureFile(root string, parts ...string) (*os.File, error) {
	cur := root
	for _, part := range parts {
		for _, seg := range strings.Split(filepath.ToSlash(part), "/") {
			if seg == "" || seg == "." || seg == ".." {
				return nil, errors.New("invalid relative capture path")
			}
			cur = filepath.Join(cur, seg)
			info, err := os.Lstat(cur)
			if err != nil {
				return nil, fmt.Errorf("opening %s: %w", cur, err)
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return nil, errors.New("unexpected link in capture")
			}
		}
	}
	info, err := os.Lstat(cur)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", cur, err)
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular capture file")
	}
	f, err := os.Open(cur)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", cur, err)
	}
	return f, nil
}

const maxInspectPayloadBytes = 100 * 1024 * 1024

func readInspectPayload(root string, row InspectRow) (*InspectPayload, error) {
	if row.Result != "saved" {
		return nil, fmt.Errorf("exchange %d has no saved case. Only --save-cases writes plaintext fixtures", row.Index)
	}
	readPart := func(suffix string) (string, error) {
		name := fmt.Sprintf("capture-%010d.%s", row.Index, suffix)
		f, err := openCaptureFile(root, app.CasesDir, Dir, name)
		if err != nil {
			return "", err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return "", err
		}
		// TOML escapes can expand an input byte into six characters.
		if info.Size() > maxInspectPayloadBytes {
			return "", errors.New("capture file too large")
		}
		data, err := io.ReadAll(io.LimitReader(f, maxInspectPayloadBytes+1))
		if err != nil {
			return "", fmt.Errorf("reading a saved UTF-8 capture: %w", err)
		}
		if int64(len(data)) > maxInspectPayloadBytes {
			return "", errors.New("capture file too large")
		}
		if !utf8.Valid(data) {
			return "", errors.New("reading a saved UTF-8 capture: invalid UTF-8")
		}
		return string(data), nil
	}
	fixtureTOML, err := readPart("toml")
	if err != nil {
		return nil, err
	}
	responseBody, err := readPart("body")
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := toml.Unmarshal([]byte(fixtureTOML), &doc); err != nil {
		return nil, errors.New("invalid saved TOML")
	}
	reqTable, _ := doc["request"].(map[string]any)
	respTable, _ := doc["response"].(map[string]any)
	method, okMethod := reqTable["method"].(string)
	status, okStatus := respTable["status"].(int64)
	if !okMethod || !okStatus ||
		method != row.Method ||
		row.Status == nil || int64(*row.Status) != status ||
		row.ResponseBytes == nil || len(responseBody) != *row.ResponseBytes {
		return nil, errors.New("saved case disagrees with the trace")
	}
	return &InspectPayload{
		FixtureTOML:  fixtureTOML,
		ResponseBody: responseBody,
	}, nil
}

type rawInspectRow struct {
	Index         *int    `json:"index"`
	Method        *string `json:"method"`
	Status        *int    `json:"status"`
	ElapsedMS     *uint64 `json:"elapsed_ms"`
	RequestBytes  *int    `json:"request_bytes"`
	ResponseBytes *int    `json:"response_bytes"`
	Result        *string `json:"result"`
	Case          *string `json:"case"`
}

func decodeInspectRow(line []byte, lineNum int) (InspectRow, error) {
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.DisallowUnknownFields()
	var raw rawInspectRow
	if err := dec.Decode(&raw); err != nil {
		return InspectRow{}, fmt.Errorf("invalid trace at line %d", lineNum)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return InspectRow{}, fmt.Errorf("invalid trace at line %d", lineNum)
	}
	if raw.Index == nil || raw.Method == nil || raw.ElapsedMS == nil || raw.RequestBytes == nil || raw.Result == nil {
		return InspectRow{}, fmt.Errorf("invalid trace at line %d", lineNum)
	}
	if *raw.RequestBytes < 0 {
		return InspectRow{}, fmt.Errorf("invalid trace at line %d", lineNum)
	}
	if raw.Status != nil && (*raw.Status < 0 || *raw.Status > 65535) {
		return InspectRow{}, fmt.Errorf("invalid trace at line %d", lineNum)
	}
	if raw.ResponseBytes != nil && *raw.ResponseBytes < 0 {
		return InspectRow{}, fmt.Errorf("invalid trace at line %d", lineNum)
	}
	return InspectRow{
		Index:         *raw.Index,
		Method:        *raw.Method,
		Status:        raw.Status,
		ElapsedMS:     *raw.ElapsedMS,
		RequestBytes:  *raw.RequestBytes,
		ResponseBytes: raw.ResponseBytes,
		Result:        *raw.Result,
		Case:          raw.Case,
	}, nil
}

// Inspect reads and filters an offline capture directory written by `app capture`.
func Inspect(root string, filter InspectFilter) (*InspectReport, error) {
	method := ""
	if filter.Method != "" {
		method = strings.ToUpper(filter.Method)
		if !validInspectMethod(method) {
			return nil, errors.New("unknown method category")
		}
	}
	if filter.Status != nil && (*filter.Status < 0 || *filter.Status > 65535) {
		return nil, fmt.Errorf("status out of range: %d", *filter.Status)
	}
	if filter.Limit < 0 {
		return nil, errors.New("--limit must be non-negative")
	}

	f, err := openCaptureFile(root, "trace.jsonl")
	if err != nil {
		return nil, err
	}
	defer f.Close()

	reader := bufio.NewReader(f)
	report := &InspectReport{
		Statuses: map[int]int{},
		Outcomes: map[string]int{},
		Rows:     []InspectRow{},
	}

	const maxLineBytes = 4096
	for {
		line, err := readBoundedLine(reader, maxLineBytes+1)
		if err != nil {
			return nil, err
		}
		if len(line) == 0 {
			break
		}
		index := report.Total + 1
		if len(line) > maxLineBytes {
			return nil, fmt.Errorf("trace line %d is too long", index)
		}
		row, err := decodeInspectRow(line, index)
		if err != nil {
			return nil, err
		}
		saved := row.Result == "saved"
		failed := row.Result == "upstream_error"
		expectedCase := fmt.Sprintf("capture-%010d", index)
		caseOK := (!saved && row.Case == nil) || (saved && row.Case != nil && *row.Case == expectedCase)
		if row.Index != index ||
			!validInspectMethod(row.Method) ||
			!validInspectResult(row.Result) ||
			!caseOK ||
			(row.Status == nil) != failed ||
			(row.ResponseBytes == nil) != failed {
			return nil, fmt.Errorf("inconsistent trace at line %d", index)
		}
		report.Total++
		if method != "" && method != row.Method {
			continue
		}
		if filter.Status != nil && (row.Status == nil || *filter.Status != *row.Status) {
			continue
		}
		if row.ElapsedMS < filter.MinMS {
			continue
		}
		if filter.ShowCase != nil && *filter.ShowCase != index {
			continue
		}
		report.Selected++
		if row.Status != nil {
			report.Statuses[*row.Status]++
		}
		report.Outcomes[row.Result]++
		if report.SlowestMS == nil || row.ElapsedMS > *report.SlowestMS {
			v := row.ElapsedMS
			report.SlowestMS = &v
		}
		if filter.ShowCase != nil {
			p, err := readInspectPayload(root, row)
			if err != nil {
				return nil, err
			}
			report.Payload = p
		}
		if len(report.Rows) < filter.Limit {
			report.Rows = append(report.Rows, row)
		}
	}
	if filter.ShowCase != nil && report.Selected != 1 {
		return nil, errors.New("no matching saved exchange")
	}
	return report, nil
}

func readBoundedLine(r *bufio.Reader, limit int) ([]byte, error) {
	var out []byte
	for len(out) < limit {
		b, err := r.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return out, nil
			}
			return nil, err
		}
		out = append(out, b)
		if b == '\n' {
			break
		}
	}
	return out, nil
}
