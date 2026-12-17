package security

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrNonLoopback is returned when a target URL or redirect points off loopback.
var ErrNonLoopback = errors.New("non-loopback target refused")

// ValidateLoopbackURL checks that raw is an http/https URL targeting a loopback
// host only (localhost, 127.0.0.0/8, or ::1) with no embedded credentials.
func ValidateLoopbackURL(raw string) (*url.URL, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("%w: URL is empty", ErrNonLoopback)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid URL: %v", ErrNonLoopback, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("%w: scheme %q is not http or https", ErrNonLoopback, u.Scheme)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%w: URL must not embed credentials; pass secrets via identity headers_env", ErrNonLoopback)
	}
	host := u.Hostname()
	if !isLoopbackHost(host) {
		return nil, fmt.Errorf("%w: host %q is not loopback (only localhost, 127.0.0.0/8, and ::1 are allowed)", ErrNonLoopback, host)
	}
	return u, nil
}

// isLoopbackHost returns true only for literal "localhost" or a loopback IP literal.
func isLoopbackHost(host string) bool {
	if host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	// Strip IPv6 zone IDs if any before parsing.
	if i := strings.IndexByte(host, '%'); i >= 0 {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// SafeDisplayURL returns scheme://host (never userinfo, query, or fragments) for reports.
func SafeDisplayURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + u.Host
}

// NewLoopbackClient builds an HTTP client that can only dial loopback IPs and
// refuses any redirect leaving loopback.
func NewLoopbackClient(timeout time.Duration, followRedirects bool) *http.Client {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	dialer := &net.Dialer{
		Timeout:   timeout,
		KeepAlive: 15 * time.Second,
	}
	transport := &http.Transport{
		Proxy: nil, // Never route loopback checks through an external HTTP proxy.
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid dial address %q", ErrNonLoopback, addr)
			}
			if !isLoopbackHost(host) {
				return nil, fmt.Errorf("%w: dial host %q is not loopback", ErrNonLoopback, host)
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			var lastErr error
			for _, ipAddr := range ips {
				if !ipAddr.IP.IsLoopback() {
					return nil, fmt.Errorf("%w: host %q resolved to non-loopback IP %s", ErrNonLoopback, host, ipAddr.IP)
				}
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, fmt.Errorf("%w: host %q resolved to no loopback address", ErrNonLoopback, host)
		},
		MaxIdleConns:          16,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: timeout,
	}

	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if _, err := ValidateLoopbackURL(req.URL.String()); err != nil {
				return fmt.Errorf("%w: redirect to %s refused", ErrNonLoopback, SafeDisplayURL(req.URL.String()))
			}
			if !followRedirects {
				return http.ErrUseLastResponse
			}
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			return nil
		},
	}
}

// CheckResponseRedirect verifies that a 3xx response's Location header does not
// point off loopback, even when the client does not automatically follow redirects.
func CheckResponseRedirect(resp *http.Response, reqURL *url.URL) error {
	if resp == nil || resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return nil
	}
	loc := strings.TrimSpace(resp.Header.Get("Location"))
	if loc == "" {
		return nil
	}
	target, err := reqURL.Parse(loc)
	if err != nil {
		return fmt.Errorf("%w: unparseable redirect location", ErrNonLoopback)
	}
	if _, err := ValidateLoopbackURL(target.String()); err != nil {
		return fmt.Errorf("%w: redirect off loopback to %s", ErrNonLoopback, SafeDisplayURL(target.String()))
	}
	return nil
}
