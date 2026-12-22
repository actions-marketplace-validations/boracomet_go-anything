package mcp

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"unicode/utf8"
)

const (
	// maxRequestBytes is the longest request line the server reads, its line ending not counted.
	maxRequestBytes = 32 << 20
	// maxRunningCalls is how many tools/call may run at once. Each is a process of its own.
	maxRunningCalls = 32
)

var (
	errTooLarge = fmt.Errorf("request too large: a request line is at most %d bytes", maxRequestBytes)
	errNotUTF8  = errors.New("parse error: the request is not UTF-8")
)

// readRequest reads one line without its ending. A line over the limit is read to its end, so the
// next request is still found, and not kept: errTooLarge. One that is not UTF-8 is errNotUTF8.
// Neither ends the server; any other error, io.EOF among them, ends the input, and the line that
// comes with it is the last one.
func readRequest(r *bufio.Reader) (line []byte, refused, end error) {
	tooLarge := false
	for {
		part, err := r.ReadSlice('\n')
		if !tooLarge {
			// Two bytes over: the ending is not counted, and is known only once it was read.
			if tooLarge = len(line)+len(part) > maxRequestBytes+2; tooLarge {
				line = nil
			} else {
				line = append(line, part...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		end = err
		break
	}
	if rest, ended := bytes.CutSuffix(line, []byte("\n")); ended {
		line = bytes.TrimSuffix(rest, []byte("\r"))
	}
	switch {
	case tooLarge || len(line) > maxRequestBytes:
		return nil, errTooLarge, end
	case !utf8.Valid(line):
		return nil, errNotUTF8, end
	}
	return line, nil, end
}

// tooManyCalls is the answer to a tools/call over the limit; nil lets it run.
func (s *Server) tooManyCalls(req *request) map[string]any {
	s.runningMu.Lock()
	defer s.runningMu.Unlock()
	if s.active < maxRunningCalls {
		return nil
	}
	return errorResponse(req.ID, -32000, fmt.Sprintf("too many tool calls are running (%d); retry when one has finished", maxRunningCalls))
}
