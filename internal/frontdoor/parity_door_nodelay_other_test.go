//go:build !unix

package frontdoor

import "errors"

func pdoorNoDelay(uintptr) (int, error) { return 0, errors.New("not read on this system") }
