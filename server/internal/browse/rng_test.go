package browse

// rng is a small deterministic generator for the property tests: the same seed
// gives the same sequence on every run and every platform.
type rng struct{ s uint64 }

func newRng(seed uint64) *rng { return &rng{s: seed*2862933555777941757 + 3037000493} }

func (r *rng) next() uint64 {
	r.s ^= r.s << 13
	r.s ^= r.s >> 7
	r.s ^= r.s << 17
	return r.s
}

// Intn is a number in [0, n).
func (r *rng) Intn(n int) int { return int(r.next() % uint64(n)) }

// Int is a non-negative number.
func (r *rng) Int() int { return int(r.next() >> 1) }
