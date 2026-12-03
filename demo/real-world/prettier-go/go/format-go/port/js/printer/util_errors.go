// Port of Prettier 3.10.1 src/common/errors.js (ArgExpansionBailout).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

// argExpansionBailout is `throw new ArgExpansionBailout()`: panic(argExpansionBailout{}).
// printCallArguments recovers it with catchArgExpansionBailout.
type argExpansionBailout struct{}

// catchArgExpansionBailout runs fn and reports whether it panicked with argExpansionBailout
// (any other panic goes on).
func catchArgExpansionBailout(fn func()) (bailed bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(argExpansionBailout); ok {
				bailed = true
				return
			}
			panic(r)
		}
	}()
	fn()
	return false
}
