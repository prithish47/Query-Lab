package main

import "math/bits"

// Protocol 1 uses CPython's integer-seeded MT19937 and randrange sampling.
// Changing to math/rand would silently invalidate every saved investigation.
type generator struct {
	state [624]uint32
	next  int
}

func seeded(seed int) *generator {
	g := &generator{next: 624}
	s := &g.state
	s[0] = 19650218
	for i := 1; i < 624; i++ {
		s[i] = 1812433253*(s[i-1]^(s[i-1]>>30)) + uint32(i)
	}
	i := 1
	for pass := 0; pass < 2; pass++ {
		for k := 0; k < 624-pass; k++ {
			prev := s[i-1] ^ (s[i-1] >> 30)
			if pass == 0 {
				s[i] = (s[i] ^ (prev * 1664525)) + uint32(seed)
			} else {
				s[i] = (s[i] ^ (prev * 1566083941)) - uint32(i)
			}
			i++
			if i == 624 {
				s[0] = s[623]
				i = 1
			}
		}
	}
	s[0] = 1 << 31
	return g
}

func (g *generator) word() uint32 {
	if g.next == 624 {
		for i := range g.state {
			v := g.state[i]&0x80000000 | g.state[(i+1)%624]&0x7fffffff
			g.state[i] = g.state[(i+397)%624] ^ (v >> 1)
			if v&1 != 0 {
				g.state[i] ^= 0x9908b0df
			}
		}
		g.next = 0
	}
	y := g.state[g.next]
	g.next++
	y ^= y >> 11
	y ^= (y << 7) & 0x9d2c5680
	y ^= (y << 15) & 0xefc60000
	return y ^ (y >> 18)
}

func (g *generator) below(n int) int {
	shift := 32 - bits.Len(uint(n))
	for {
		v := int(g.word() >> shift)
		if v < n {
			return v
		}
	}
}

type Order struct {
	ID, Tenant               int
	Status                   string
	Created, Cents, Customer int
}

func generate(seed, size, skew int) []Order {
	g := seeded(seed)
	rows := make([]Order, size)
	for i := range rows {
		id := i + 1
		tenant := 1
		if g.below(100) >= skew {
			tenant = 2 + g.below(100)
		}
		state := g.below(100)
		status := "paid"
		if state < 12 {
			status = "pending"
		} else if state >= 95 {
			status = "refunded"
		}
		rows[i] = Order{id, tenant, status, 1700000000 + id/4 - g.below(120), 100 + g.below(49900), 1 + g.below(5000)}
	}
	return rows
}
