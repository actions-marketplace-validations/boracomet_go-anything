//go:build unix

package frontdoor

import "syscall"

// pdoorNoDelay reads TCP_NODELAY of a socket.
func pdoorNoDelay(fd uintptr) (int, error) {
	return syscall.GetsockoptInt(int(fd), syscall.IPPROTO_TCP, syscall.TCP_NODELAY)
}
