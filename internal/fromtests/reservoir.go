package fromtests

import "hash/fnv"

// reservoir is the distinct calls kept for one function: a sample of the whole run, not its
// first perFunction calls. Keeping the first N records one data source when a workload walks its
// sources in order (the reference's issue #1071: 1,000 calls, all from one source, caught 0 of
// 12 planted bugs). It is seeded by the function's name, so the same run keeps the same sample.
type reservoir struct {
	seed  uint64
	seen  uint64
	slots []string
}

func newReservoir(name string) *reservoir {
	h := fnv.New64a()
	h.Write([]byte(name))
	return &reservoir{seed: h.Sum64()}
}

func (r *reservoir) offer(line string) {
	r.seen++
	if len(r.slots) < perFunction {
		r.slots = append(r.slots, line)
		return
	}
	// The seen-th call takes a random slot with probability perFunction / seen.
	if pick := splitmix64(r.seed^r.seen) % r.seen; pick < perFunction {
		r.slots[pick] = line
	}
}

func splitmix64(x uint64) uint64 {
	z := x + 0x9E3779B97F4A7C15
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	return z ^ (z >> 31)
}
