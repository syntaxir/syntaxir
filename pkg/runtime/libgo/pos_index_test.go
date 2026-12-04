package libgo

import (
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"
)

// boundaries returns the character boundaries of s as decoding finds them, with the end of s, and
// the position of each.
func boundaries(s string) (offs []int) {
	for i := 0; i < len(s); {
		offs = append(offs, i)
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	return append(offs, len(s))
}

// checkIndex checks every conversion of a fresh index of s, and its inverse, against a decoding from
// the start, in the order order gives (forward, backward, random, or frontier: forward, each boundary
// again after the one before it, as the nodes of a tree convert their ends at the frontier of a parse),
// so that the index is built in different steps and its cursor moves forward, stays and moves back;
// and validity of every range of boundaries against utf8.ValidString.
func checkIndex(t *testing.T, s string, order string, rng *rand.Rand) {
	t.Helper()
	offs := boundaries(s)
	idx := make([]int, len(offs))
	for i := range idx {
		idx[i] = i
	}
	switch order {
	case "backward":
		for i, j := 0, len(idx)-1; i < j; i, j = i+1, j-1 {
			idx[i], idx[j] = idx[j], idx[i]
		}
	case "random":
		rng.Shuffle(len(idx), func(i, j int) { idx[i], idx[j] = idx[j], idx[i] })
	case "frontier":
		idx = idx[:0]
		for i := range offs {
			idx = append(idx, i, max(i-1, 0), i, i)
		}
	}
	var x posIndex
	x.reset(s)
	for _, pos := range idx {
		off := offs[pos]
		if got := x.position(off); got != pos {
			t.Fatalf("%q (%s): position(%d) = %d, want %d", s, order, off, got, pos)
		}
	}
	var y posIndex
	y.reset(s)
	for _, pos := range idx {
		if got := y.offset(pos); got != offs[pos] {
			t.Fatalf("%q (%s): offset(%d) = %d, want %d", s, order, pos, got, offs[pos])
		}
	}
	var z posIndex
	z.reset(s)
	for k := 0; k < 64 && len(offs) > 1; k++ {
		i, j := rng.IntN(len(offs)), rng.IntN(len(offs))
		if i > j {
			i, j = j, i
		}
		if got, want := z.valid(offs[i], offs[j]), utf8.ValidString(s[offs[i]:offs[j]]); got != want {
			t.Fatalf("%q: valid(%d, %d) = %v, want %v", s, offs[i], offs[j], got, want)
		}
	}
}

// TestPosIndex checks the index on inputs with characters split by block boundaries, invalid bytes
// of every kind and long ASCII prefixes, against a brute-force count at every offset.
func TestPosIndex(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	cases := []string{
		"", "a", "é", "\xff", "日本語", "a\xffb", "\x80\x80", "\xef\xbf\xbd",
		strings.Repeat("a", 63) + "é" + strings.Repeat("b", 70),
		strings.Repeat("a", 62) + "日" + strings.Repeat("b", 64),
		strings.Repeat("a", 61) + "𝄞" + strings.Repeat("c", 200),
		strings.Repeat("a", 64*70) + "é",
		strings.Repeat("a", 64*70) + "\xff" + strings.Repeat("a", 64*3),
		strings.Repeat("日", 1000),
		strings.Repeat("x\xe6\x97", 100),           // truncated sequences
		strings.Repeat("\xc0\xaf\xed\xa0\x80", 50), // overlong form and a surrogate encoding
		strings.Repeat("é", 32) + strings.Repeat("a", 64*80) + strings.Repeat("é", 32),
	}
	pieces := []string{"a", "bc", "é", "日", "𝄞", "\xff", "\x80", "\xe6\x97", "\xf0\x9d", "\n", "\xef\xbf\xbd", strings.Repeat("z", 64)}
	for range 200 {
		var b strings.Builder
		for range rng.IntN(300) {
			b.WriteString(pieces[rng.IntN(len(pieces))])
		}
		cases = append(cases, b.String())
	}
	for _, s := range cases {
		for _, order := range []string{"forward", "backward", "random", "frontier"} {
			checkIndex(t, s, order, rng)
		}
	}
}

// TestLeadBytes checks the word-at-a-time count of the bytes that are not continuation bytes against a
// count byte by byte, on every length and alignment of random bytes.
func TestLeadBytes(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	b := make([]byte, 80)
	for range 200 {
		for i := range b {
			b[i] = byte(rng.Uint32())
		}
		s := string(b)
		for i := 0; i <= len(s); i++ {
			for j := i; j <= len(s); j++ {
				want := 0
				for _, c := range []byte(s[i:j]) {
					if c&0xC0 != 0x80 {
						want++
					}
				}
				if got := leadBytes(s[i:j]); got != want {
					t.Fatalf("leadBytes(%q) = %d, want %d", s[i:j], got, want)
				}
			}
		}
	}
}

// FuzzPosIndex checks the index against the brute-force count on fuzzed inputs.
func FuzzPosIndex(f *testing.F) {
	f.Add([]byte("a\xffé日本"))
	f.Fuzz(func(t *testing.T, b []byte) {
		checkIndex(t, string(b), "random", rand.New(rand.NewPCG(uint64(len(b)), 7)))
	})
}
