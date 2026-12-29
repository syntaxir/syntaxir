package libgo

import (
	"math/bits"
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
// so that the index is built in different steps; validity of every range of boundaries against
// utf8.ValidString; and each block built against the block that decoding from the start gives.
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
		before := x.counted
		if got := x.position(off); got != pos {
			t.Fatalf("%q (%s): position(%d) = %d, want %d", s, order, off, got, pos)
		}
		// The build goes no further than the block of the offset that a conversion needs.
		want := max(before, off>>posBlockBits+1)
		if off == 0 {
			want = before
		}
		if len(x.counts) != want || x.counted != len(x.counts) {
			t.Fatalf("%q (%s): position(%d) leaves %d blocks built, %d counted, want %d", s, order, off, len(x.counts), x.counted, want)
		}
	}
	checkBlocks(t, s, &x)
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

// decodedBlocks returns the counts, with the invalid flag, and the masks of the blocks of s, through
// the block of its end, by decoding from the start one character at a time.
func decodedBlocks(s string) ([]uint32, []uint64) {
	nb := len(s)>>posBlockBits + 1
	counts, starts := make([]uint32, nb), make([]uint64, nb)
	chars := 0
	for b := range nb {
		counts[b] = uint32(chars)
		for _, off := range boundaries(s) {
			if off>>posBlockBits == b && off < len(s) {
				starts[b] |= 1 << uint(off&(posBlock-1))
				if r, size := utf8.DecodeRuneInString(s[off:]); r == utf8.RuneError && size == 1 {
					counts[b] |= posInvalid
				}
			}
		}
		chars += bits.OnesCount64(starts[b])
	}
	return counts, starts
}

// checkBlocks checks every block that x has built against decodedBlocks: its count, its invalid flag
// (a character that starts in it is ill formed) and its mask.
func checkBlocks(t *testing.T, s string, x *posIndex) {
	t.Helper()
	counts, starts := decodedBlocks(s)
	for b := range x.counts {
		if x.counts[b] != counts[b] || x.starts[b] != starts[b] {
			t.Fatalf("%q: block %d is count %#x mask %#x, want %#x %#x", s, b, x.counts[b], x.starts[b], counts[b], starts[b])
		}
	}
}

// TestPosIndexCounted checks the two bounds of the index: a conversion of the parse, a validity test,
// the inverse and the block reads of decoded text count the blocks through the one they need, an
// observer's conversion builds without counting, and the ASCII prefix extends over counted blocks only.
func TestPosIndexCounted(t *testing.T) {
	s := strings.Repeat("a", 64*3) + "é" + strings.Repeat("b", 64*3)
	// The prefix after two counted blocks and after all of them; the reference build keeps none.
	ascii2, ascii := 128, 64*3
	if !posASCIIPrefix {
		ascii2, ascii = 0, 0
	}
	var x posIndex
	x.reset(s)
	if got := x.observedPosition(64*5 + 1); got != 64*5 {
		t.Fatalf("observedPosition = %d, want %d", got, 64*5)
	}
	if len(x.counts) != 6 || x.counted != 0 || x.bytes() != 0 || x.ascii != 0 {
		t.Fatalf("an observer's conversion leaves %d built, %d counted, %d bytes, ascii %d; want 6, 0, 0, 0", len(x.counts), x.counted, x.bytes(), x.ascii)
	}
	if got := x.position(70); got != 70 || x.counted != 2 || x.bytes() != 2*posBlockBytes || x.ascii != ascii2 {
		t.Fatalf("position(70) = %d with %d counted, %d bytes, ascii %d; want 70, 2, %d, %d", got, x.counted, x.bytes(), x.ascii, 2*posBlockBytes, ascii2)
	}
	if !x.valid(200, 260) || x.counted != 5 {
		t.Fatalf("valid(200, 260) counts %d blocks, want 5", x.counted)
	}
	if x.ascii != ascii {
		t.Fatalf("ascii %d, want %d", x.ascii, ascii)
	}
	if got := x.offset(len(s) - 2); got != len(s)-1 || x.counted != len(s)>>posBlockBits+1 {
		t.Fatalf("offset(%d) = %d with %d counted, want %d with %d", len(s)-2, got, x.counted, len(s)-1, len(s)>>posBlockBits+1)
	}
	// The start of the input needs no block, in either direction.
	var start posIndex
	start.reset("é" + s)
	if p, o := start.position(0), start.offset(0); p != 0 || o != 0 || start.counted != 0 {
		t.Fatalf("position(0) = %d and offset(0) = %d with %d counted, want 0, 0, 0", p, o, start.counted)
	}
	var y posIndex
	y.reset(s)
	y.ensure(64*4 + 3)
	if y.counted != 5 || y.firstStart(64*3+40) != 64*3 {
		t.Fatalf("ensure counts %d, firstStart %d; want 5, %d", y.counted, y.firstStart(64*3+40), 64*3)
	}
	// A block of invalid bytes has a start at every byte, as an ASCII block does, and is still no part
	// of the ASCII prefix: its text is decoded.
	v := strings.Repeat("\xff", 64) + "a"
	var u posIndex
	u.reset(v)
	if got := u.position(65); got != 65 || u.ascii != 0 || u.valid(0, 1) {
		t.Fatalf("position(65) = %d with ascii %d, valid(0, 1) %v; want 65, 0, false", got, u.ascii, u.valid(0, 1))
	}
	// A block whose last byte leads a character that ends in the next block has a start at every
	// byte, and is no part of the ASCII prefix: the position after that character is at the offset
	// after it.
	q := strings.Repeat("a", 63) + "é" + strings.Repeat("b", 64)
	var r posIndex
	r.reset(q)
	if got := r.position(65); got != 64 || r.ascii != 0 {
		t.Fatalf("position(65) = %d with ascii %d, want 64, 0", got, r.ascii)
	}
	if got := r.offset(64); got != 65 {
		t.Fatalf("offset(64) = %d, want 65", got)
	}
	// An input whose length is a multiple of the block: the end lies in an empty block of its own,
	// built and counted only when the end is converted.
	z := strings.Repeat("é", 64)
	var w posIndex
	w.reset(z)
	if got := w.position(len(z) - 2); got != 63 || len(w.counts) != 2 {
		t.Fatalf("position(%d) = %d with %d blocks, want 63 with 2", len(z)-2, got, len(w.counts))
	}
	if got := w.position(len(z)); got != 64 || len(w.counts) != 3 || w.counted != 3 || w.starts[2] != 0 {
		t.Fatalf("position(end) = %d with %d blocks built, %d counted; want 64, 3, 3 and an empty mask", got, len(w.counts), w.counted)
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
		strings.Repeat("a", 63) + "\xe6\x97" + strings.Repeat("b", 64),     // truncated across a block's end
		strings.Repeat("a", 63) + "\xe0\x80\x80" + strings.Repeat("b", 64), // overlong form across a block's end
		strings.Repeat("a", 62) + "\xed\xa0\x80" + strings.Repeat("b", 64), // encoded surrogate across a block's end
		strings.Repeat("a", 61) + "\xf4\x90\x80\x80b",                      // value above U+10FFFF across a block's end
		strings.Repeat("a", 63) + "\xf5\xff\xc0\xc1" + strings.Repeat("é", 40),
		strings.Repeat("a", 63) + "\xf0\x9d\x84", // truncated at the end of the input
		strings.Repeat("é", 32) + "\x80" + strings.Repeat("日", 30) + "\xbf",
		strings.Repeat("a", 64*4), strings.Repeat("日", 64), // lengths that are multiples of the block
	}
	pieces := []string{"a", "bc", "é", "日", "𝄞", "\xff", "\x80", "\xe6\x97", "\xf0\x9d", "\n", "\xef\xbf\xbd", strings.Repeat("z", 64),
		"\xc0\xaf", "\xed\xa0\x80", "\xf4\x90\x80\x80", "\xf5", "\xe0\x80"}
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

// TestPosIndexBorders checks the index with a character of every width and every kind of ill-formed
// sequence at each offset around the border of a block, after a block of ASCII and after one that is
// not, with every number of bytes after it that the word at a time and the end of the input tell apart.
func TestPosIndexBorders(t *testing.T) {
	rng := rand.New(rand.NewPCG(9, 10))
	for _, c := range []string{
		"a", "é", "日", "𝄞", "\xef\xbf\xbd", "\u0800", "\ud7ff", "\ue000", "\U0010ffff",
		"\x80", "\xbf", "\xff", "\xc0\xaf", "\xc3", "\xe6", "\xe6\x97", "\xe0\x80\x80", "\xe0\x9f\xbf", "\xed\xa0\x80",
		"\xf0\x9d", "\xf0\x9d\x84", "\xf0\x80\x80\x80", "\xf4\x90\x80\x80", "\xf5\x80\x80\x80",
	} {
		for _, first := range []string{strings.Repeat("a", posBlock), strings.Repeat("é", posBlock/2)} {
			for at := posBlock - 9; at <= posBlock+1; at++ {
				for _, after := range []int{0, 1, 2, 3, 7, 8, 9, posBlock, posBlock + 8} {
					checkIndex(t, first+strings.Repeat("b", at)+c+strings.Repeat("c", after), "random", rng)
				}
				checkIndex(t, first+strings.Repeat("b", at)+c+c+c+"é", "backward", rng)
			}
		}
	}
}

// TestRuneSize checks the size of a character against the decoder for every lead byte that is not
// ASCII, every second byte, and the third and fourth bytes around the range of continuation bytes, in
// inputs that end after each of them.
func TestRuneSize(t *testing.T) {
	edges := []byte{0x00, 0x7f, 0x80, 0xbf, 0xc0, 0xff}
	for lead := 0x80; lead <= 0xff; lead++ {
		for second := range 256 {
			for _, third := range edges {
				for _, fourth := range edges {
					s := string([]byte{'x', byte(lead), byte(second), third, fourth})
					for end := 2; end <= len(s); end++ {
						_, want := utf8.DecodeRuneInString(s[1:end])
						if got := runeSize(s[:end], 1); got != want {
							t.Fatalf("runeSize(%q, 1) = %d, want %d", s[:end], got, want)
						}
					}
				}
			}
		}
	}
}

// TestLeadMask checks the word-at-a-time mask of the bytes that are not continuation bytes against a
// test byte by byte, on every length up to a block and alignment of random bytes.
func TestLeadMask(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	b := make([]byte, 80)
	for range 200 {
		for i := range b {
			b[i] = byte(rng.Uint32())
		}
		s := string(b)
		for i := 0; i <= len(s); i++ {
			for j := i; j <= min(len(s), i+posBlock); j++ {
				var want uint64
				for k, c := range []byte(s[i:j]) {
					if c&0xC0 != 0x80 {
						want |= 1 << uint(k)
					}
				}
				if got := leadMask(s, i, j); got != want {
					t.Fatalf("leadMask(%q) = %#x, want %#x", s[i:j], got, want)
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
