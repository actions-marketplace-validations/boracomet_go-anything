//go:build !unix

package audit

import "os"

// lock is a no-op where there is no flock: an O_APPEND write of one line still lands whole, and
// a torn last line is closed before the next entry by Append.
func lock(*os.File) (func(), error) { return func() {}, nil }
