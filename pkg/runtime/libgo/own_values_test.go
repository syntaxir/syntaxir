package libgo

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unsafe"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestOwnTextEqualsDocumentText edits texts of both units and compares each text of a parse whose values
// have storage of their own with the text of the chunks, whose storage it does not share.
func TestOwnTextEqualsDocumentText(t *testing.T) {
	inserted := []string{"", "x", "é", "世界", "\xff", strings.Repeat("0123é", 900)}
	for _, unit := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
		for _, initial := range []string{"", "aé世", strings.Repeat("aé世 ", 3000)} {
			r := rand.New(rand.NewPCG(5, uint64(len(initial))))
			d := testDocumentState(&Rule{Name: "main"}, initial, unit)
			for step := range 60 {
				n := d.units()
				start := r.IntN(n + 1)
				end := start + r.IntN(min(40, n-start)+1)
				if _, err := d.editReuse(start, end, inserted[r.IntN(len(inserted))]); err != nil {
					// The range splits a character.
					continue
				}
				p := &Parser{Document: d}
				p.startOwnValues()
				for range 12 {
					a := r.IntN(d.size() + 1)
					b := a + r.IntN(min(5000>>r.IntN(12), d.size()-a)+1)
					got := p.Text(a, b)
					want, copied := d.textOf(a, b)
					if got != want {
						t.Fatalf("%v, edit %d: text [%d,%d) = %q, want %q", unit, step, a, b, got, want)
					}
					if got != "" && !copied && unsafe.StringData(got) == unsafe.StringData(want) {
						t.Fatalf("%v, edit %d: text [%d,%d) is a part of a chunk", unit, step, a, b)
					}
				}
			}
		}
	}
}

// TestOwnValuesShareNoStorage takes storage from every allocator of a parse whose values have storage of
// their own, and checks that no two results lie in one allocation, by the capacity that each chunk has
// left. In a parse from scratch, the control, consecutive results of each do.
func TestOwnValuesShareNoStorage(t *testing.T) {
	for _, own := range []bool{false, true} {
		p := &Parser{}
		var c, l Chunk[int]
		var a tarena[int]
		var s memoSides
		if own {
			p.startOwnValues()
			c.OwnValues()
			l.OwnValues()
			a.own, s.own = true, true
		}
		// Past the values that a Chunk allocates on their own in every parse.
		for range 4 {
			Alloc(&c)
			AllocSlice(&l, 3)
		}
		p.NewNode(Data{})
		p.Nodes(3)
		p.fields(2)
		p.values(2)
		p.NewSide()
		p.Keep([]ExpID{1, 2})
		a.slice(3)
		s.ext()
		s.rare()
		s.ext()
		s.rare()
		left := []bool{
			len(p.nodeSlab) != 0, len(p.ptrSlab) != 0, len(p.fieldSlab) != 0, len(p.valueSlab) != 0,
			len(p.sideSlab) != 0, cap(p.arena) != len(p.arena), len(c.free) != 0, len(l.free) != 0, len(a.chunks) != 0,
		}
		if slices.Contains(left, own) {
			t.Errorf("own %v: storage left for the next value, by allocator: %v", own, left)
		}
		if own && (len(s.exts) != 0 || len(s.rares) != 0) {
			t.Error("a chunk of records is left for the next entry")
		}
	}
}

// TestChunksOfLongEditHaveOwnStorage inserts a string of many chunks into an empty text and checks that no
// chunk is a part of it, so that a chunk that later edits leave does not keep it.
func TestChunksOfLongEditHaveOwnStorage(t *testing.T) {
	d := testDocumentState(&Rule{Name: "main"}, "", sxirinput.Bytes)
	long := strings.Repeat("0123456789", docChunkTarget)
	if _, err := d.editReuse(0, 0, long); err != nil {
		t.Fatal(err)
	}
	if len(d.chunks) < 2 {
		t.Fatalf("%d chunks, want several", len(d.chunks))
	}
	lo := uintptr(unsafe.Pointer(unsafe.StringData(long)))
	for i, c := range d.chunks {
		if at := uintptr(unsafe.Pointer(unsafe.StringData(c.s))); at >= lo && at < lo+uintptr(len(long)) {
			t.Errorf("chunk %d is a part of the inserted string", i)
		}
	}
}

// TestReleaseTextLetsGoOfALongerText deletes most of a text and drops the history, and checks that the
// buffer, the list of the chunks and the chunks themselves then take storage in proportion to the text that
// is left, which stays the same. An edit whose result is one chunk copies it too, so that the text of the
// caller goes with the call.
func TestReleaseTextLetsGoOfALongerText(t *testing.T) {
	for _, unit := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
		for _, left := range []int{0, 5, 3000, 100_000} {
			given := strings.Repeat("0123456789", 20_000)
			d := testDocumentState(&Rule{Name: "main"}, given, unit)
			within := func(s, of string) bool {
				at, from := uintptr(unsafe.Pointer(unsafe.StringData(s))), uintptr(unsafe.Pointer(unsafe.StringData(of)))
				return s != "" && at >= from && at < from+uintptr(len(of))
			}
			if _, err := d.editReuse(left, len(given), ""); err != nil {
				t.Fatal(err)
			}
			if cap(d.buf) < len(given) {
				t.Fatalf("%v, %d left: the edit alone gave up the buffer", unit, left)
			}
			d.resetHistory()
			if len(d.buf) != left || d.buf == nil {
				t.Fatalf("%v, %d left: the buffer has %d bytes, nil %t", unit, left, len(d.buf), d.buf == nil)
			}
			// The text of 100,000 bytes is half of the text as given and keeps the storage.
			small := docTextSlack*left < len(given)
			if small && (cap(d.buf) > docTextSlack*left || cap(d.chunks) > docTextSlack*len(d.chunks)) {
				t.Errorf("%v, %d left: room for %d bytes and %d chunks, of %d", unit, left, cap(d.buf), cap(d.chunks), len(d.chunks))
			}
			for i, c := range d.chunks {
				if small && within(c.s, given) {
					t.Errorf("%v, %d left: chunk %d is a part of the text as given", unit, left, i)
				}
			}
			checkDocumentText(t, d, []rune(given[:left]))
			// The next edit works on the smaller storage.
			inserted := strings.Repeat("x", 100)
			if _, err := d.editReuse(left, left, inserted); err != nil {
				t.Fatal(err)
			}
			checkDocumentText(t, d, []rune(given[:left]+inserted))
			for i, c := range d.chunks {
				if within(c.s, inserted) {
					t.Errorf("%v, %d left: chunk %d is a part of the inserted text", unit, left, i)
				}
			}
		}
	}
}
