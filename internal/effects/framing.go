package effects

import (
	"bufio"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// How the HTTP sink reads a request. A client that never ends a line or never sends the blank
// line must not grow the sink's memory, and a body whose framing is broken is not what the
// program sent: it is refused, never recorded as a request that arrived.

// maxHead is how many bytes the request line and headers may take together, each chunk size line,
// and the trailers after a chunked body.
const maxHead = 256 << 10

// The answers to a request the sink does not record.
const (
	badRequest     = "400 Bad Request"
	bodyTooLarge   = "413 Payload Too Large"
	headTooLarge   = "431 Request Header Fields Too Large"
	refusalsLinger = 500 * time.Millisecond
)

var errLineTooLong = errors.New("the line is over the limit")

// readLine reads one line with its ending and takes its length from budget. A line that does not
// fit is errLineTooLong; the last line of the input may have no ending.
func readLine(r *bufio.Reader, budget *int) (string, error) {
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(part) > *budget {
			return "", errLineTooLong
		}
		*budget -= len(part)
		line = append(line, part...)
		switch {
		case err == nil:
			return string(line), nil
		case errors.Is(err, bufio.ErrBufferFull):
		case len(line) > 0:
			return string(line), nil
		default:
			return "", err
		}
	}
}

// chunkSize is the size a chunk's first line gives: hex digits, then an optional extension after
// spaces, tabs and `;` (RFC 9112, 7.1).
func chunkSize(line string) (int, bool) {
	line, ended := strings.CutSuffix(line, "\r\n")
	digits, _, extended := strings.Cut(line, ";")
	if extended {
		digits = strings.TrimRight(digits, " \t")
	}
	n, err := strconv.ParseUint(digits, 16, 63)
	return int(n), ended && err == nil
}

// readChunked reads a chunked body to the empty line after its trailers; ok is false when the
// framing is broken, incomplete or over a limit.
func readChunked(r *bufio.Reader) (body []byte, ok bool) {
	for {
		// Every size line has the whole budget: many small chunks are fine, a long line is not.
		budget := maxHead
		line, err := readLine(r, &budget)
		if err != nil {
			return nil, false
		}
		n, valid := chunkSize(line)
		if !valid || n > maxBody-len(body) {
			return nil, false
		}
		if n == 0 {
			break
		}
		chunk := make([]byte, n+2)
		if _, err := io.ReadFull(r, chunk); err != nil || string(chunk[n:]) != "\r\n" {
			return nil, false
		}
		body = append(body, chunk[:n]...)
	}
	for budget := maxHead; ; {
		line, err := readLine(r, &budget)
		if err != nil {
			return nil, false
		}
		if line == "\r\n" || line == "\n" {
			return body, true
		}
	}
}

// readBody reads the body the headers announce. refused is the status to answer with instead of
// recording the request, "" when it arrived whole.
func readBody(r *bufio.Reader, header func(string) (string, bool)) (body []byte, refused string) {
	if te, _ := header("transfer-encoding"); strings.EqualFold(te, "chunked") {
		body, ok := readChunked(r)
		if !ok {
			return nil, badRequest
		}
		return body, ""
	}
	length, has := header("content-length")
	if !has {
		return nil, ""
	}
	n, err := strconv.ParseUint(length, 10, 63)
	if err != nil {
		return nil, badRequest
	}
	if n > maxBody {
		return nil, bodyTooLarge
	}
	body = make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, badRequest
	}
	return body, ""
}

// refuse answers with status and no body. What the client is still sending is read for a moment:
// closing on unread bytes resets the connection, and the client may lose the answer.
func refuse(c net.Conn, status string) {
	c.SetWriteDeadline(time.Now().Add(ioTimeout))
	io.WriteString(c, "HTTP/1.1 "+status+"\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
	if tcp, ok := c.(*net.TCPConn); ok {
		tcp.CloseWrite()
	}
	c.SetReadDeadline(time.Now().Add(refusalsLinger))
	io.CopyN(io.Discard, c, maxBody)
}
