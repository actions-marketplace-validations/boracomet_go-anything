//go:build !unix

package fromtests

import "os"

// Two captures of one file at once are not kept apart here yet: the lock is taken on unix only.
func lock(*os.File) error { return nil }

func unlock(*os.File) {}
