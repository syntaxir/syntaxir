package libgo

import (
	"strings"
	"testing"
	"unsafe"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// The text of a code-point input read in place is a slice of the input where the input is valid
// UTF-8, and a decoded copy, with U+FFFD for each invalid byte, where it is not.
func TestTextInPlace(t *testing.T) {
	source := strings.Repeat("é\xff", 1000) + "abc"
	want := strings.ReplaceAll(source, "\xff", "�")
	for _, controlled := range []bool{false, true} {
		p := &Parser{}
		if controlled {
			p.setControl(newBudgetControl(sxirruntime.Limits{Memory: 1 << 30}))
		}
		p.setSource(source, sxirinput.CodePoints)
		if got := p.Text(0, len(source)); got != want {
			t.Fatalf("controlled=%t: text differs", controlled)
		}
		dec := p.dec
		if got := p.Text(len("é"), len(source)-len("abc")); got != want[len("é"):len(want)-len("abc")] {
			t.Fatalf("controlled=%t: decoded substring differs", controlled)
		}
		// The input is decoded once, by the first text that needs it; later texts slice it.
		if p.dec != dec || unsafe.StringData(p.dec) != unsafe.StringData(dec) {
			t.Fatalf("controlled=%t: a later text decoded the input again", controlled)
		}
		for _, r := range [][2]int{{0, 3}, {2, 3}, {3, 5}, {300, 3000 - 1}, {64 * 3, 64 * 3}, {len(source) - 4, len(source)}} {
			if got, want := p.Text(r[0], r[1]), strings.ReplaceAll(source[r[0]:r[1]], "\xff", "�"); got != want {
				t.Fatalf("controlled=%t: Text(%d, %d) = %q, want %q", controlled, r[0], r[1], got, want)
			}
		}
		// A valid range of the input is a slice of it.
		end := len(source)
		if got := p.Text(end-3, end); got != "abc" || unsafe.StringData(got) != unsafe.StringData(source[end-3:]) {
			t.Fatalf("controlled=%t: the text of a valid range is not a slice of the input", controlled)
		}
		if got := p.Text(0, len("é")); got != "é" || unsafe.StringData(got) != unsafe.StringData(source) {
			t.Fatalf("controlled=%t: the text of a valid character is not a slice of the input", controlled)
		}
		// A new source replaces the index of the old one.
		p.setSource("a\xfeb", sxirinput.CodePoints)
		if got := p.Text(0, 3); got != "a�b" {
			t.Fatalf("text of a new source %q", got)
		}
		if got := p.position(3); got != 3 {
			t.Fatalf("position of the end of a new source %d", got)
		}
	}
}

// A Bytes input's text is the slice of its bytes, invalid ones included, and its offsets are its
// positions.
func TestTextBytesInPlace(t *testing.T) {
	source := "a\xffé"
	p := &Parser{}
	p.setSource(source, sxirinput.Bytes)
	if got := p.Text(0, len(source)); got != source || unsafe.StringData(got) != unsafe.StringData(source) {
		t.Fatalf("Bytes text %q is not the input", got)
	}
	if p.position(2) != 2 || p.unitsIn(0, len(source)) != uint64(len(source)) {
		t.Fatal("a Bytes offset is not its position")
	}
}

// A parse that converts no offset in code points builds no index, so that its memory count holds
// nothing for it; a conversion builds and counts the blocks through the one it needs, and no more.
func TestPositionIndexOnDemand(t *testing.T) {
	source := strings.Repeat("é", 1<<16)
	p := &Parser{}
	p.setSource(source, sxirinput.CodePoints)
	if p.idx.bytes() != 0 {
		t.Fatal("an index is built before any conversion")
	}
	if got := p.position(200); got != 100 {
		t.Fatalf("position(200) = %d", got)
	}
	if n := p.idx.bytes(); n != (200>>posBlockBits+1)*posBlockBytes || len(p.idx.counts) != 200>>posBlockBits+1 {
		t.Fatalf("a conversion near the start built %d bytes of index", n)
	}
	// A node's conversion in a counted block takes the two loads, past the ASCII prefix.
	for _, off := range []int{2, 128, 198, 200} {
		if got := p.At(off); got != int32(off/2) {
			t.Fatalf("At(%d) = %d, want %d", off, got, off/2)
		}
	}
	if got := p.offsetOf(1 << 16); got != len(source) {
		t.Fatalf("offsetOf(end) = %d", got)
	}
}

// The decoded text of a range counts the invalid characters of a block from its first character
// boundary: the bytes that a character carries into the block are continuation bytes, which decoding
// from the block's start would take for invalid ones. The empty end block and a block that holds
// only carried bytes have no boundary below the offset and take the count at the block's start.
func TestDecodedTextAfterCarry(t *testing.T) {
	source := strings.Repeat("a", 63) + "é\xffx" + strings.Repeat("b", 60) + "日\xfe" + strings.Repeat("c", 62)
	p := &Parser{}
	p.setSource(source, sxirinput.CodePoints)
	for _, r := range [][2]int{{65, 67}, {63, 67}, {0, len(source)}, {65, len(source)}, {130, len(source)}, {127, 131}, {len(source), len(source)}} {
		if got, want := p.Text(r[0], r[1]), strings.ToValidUTF8(source[r[0]:r[1]], "\uFFFD"); got != want {
			t.Fatalf("Text(%d, %d) = %q, want %q", r[0], r[1], got, want)
		}
	}
}

// A trace converts its positions through the index without counting: the memory count of the index
// and the ASCII prefix stay what the parse's own conversions made them, so that an observed parse
// counts what the same parse counts unobserved.
func TestObservedPositionCountsNothing(t *testing.T) {
	source := strings.Repeat("a", 64*4) + strings.Repeat("é", 200)
	p := &Parser{}
	p.setSource(source, sxirinput.CodePoints)
	if got := p.position(70); got != 70 {
		t.Fatalf("position(70) = %d", got)
	}
	bytes, fast := p.idx.bytes(), p.posFast
	for _, off := range []int{64 * 4, 64*4 + 2*100, len(source), len(source) + 3} {
		if got, want := p.observedPosition(off), min(off, 64*4)+max(0, min(off, len(source))-64*4)/2+max(0, off-len(source)); got != want {
			t.Fatalf("observedPosition(%d) = %d, want %d", off, got, want)
		}
	}
	if p.idx.bytes() != bytes || p.posFast != fast {
		t.Fatalf("an observer's conversions count %d bytes and a prefix to %d, want %d and %d", p.idx.bytes(), p.posFast, bytes, fast)
	}
	if got := p.position(len(source)); got != 64*4+200 || p.idx.bytes() != uint64(len(source)>>posBlockBits+1)*posBlockBytes {
		t.Fatalf("position(end) = %d with %d bytes counted", got, p.idx.bytes())
	}
}
