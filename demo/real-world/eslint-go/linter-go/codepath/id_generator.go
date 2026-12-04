// Ports eslint/lib/linter/code-path-analysis/id-generator.js (ESLint 10.15.0).

package codepath

// IDGenerator generates unique ids: prefix + a counter from 1 (an int32 that wraps back to 1,
// as the JavaScript's `(1 + n) | 0`).
type IDGenerator struct {
	prefix string
	n      int32
}

// NewIDGenerator returns a generator of ids that start with prefix.
func NewIDGenerator(prefix string) *IDGenerator {
	return &IDGenerator{prefix: prefix}
}

// Next generates an id.
func (g *IDGenerator) Next() string {
	g.n = 1 + g.n
	if g.n < 0 {
		g.n = 1
	}
	return g.prefix + itoa(int(g.n))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
