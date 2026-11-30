package libgo

import (
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// TestASCIIViewDecision checks which inputs setSource prepares as the ASCII view: every input whose
// bytes are all ASCII, when the view is asked for, and no other.
func TestASCIIViewDecision(t *testing.T) {
	for _, tc := range []struct {
		s    string
		view bool
	}{{"", true}, {"a", true}, {"{\"a\": [1]}\n\x7f", true}, {"a\xff", false}, {"a日", false}, {"\x80", false}, {"é", false}} {
		for _, asked := range []bool{false, true} {
			p := &Parser{unit: sxirinput.CodePoints}
			p.setSource(tc.s, true, asked)
			want := asked && tc.view
			if got := p.Asc == tc.s && len(p.In) == 0 && len(p.offs) == 0; got != want || (!want && p.Asc != "") {
				t.Errorf("%q asked %t: view %t (Asc %q, %d code points, %d offsets), want %t", tc.s, asked, got, p.Asc, len(p.In), len(p.offs), want)
			}
			if p.n != len([]rune(tc.s)) {
				t.Errorf("%q asked %t: length %d", tc.s, asked, p.n)
			}
		}
	}
	// A view does not survive into the next source.
	p := &Parser{unit: sxirinput.CodePoints}
	p.setSource("ab", true, true)
	p.setSource("a日", true, true)
	if p.Asc != "" || p.bs != "" || len(p.In) != 2 {
		t.Fatalf("the next source kept the view: Asc %q bs %q In %v", p.Asc, p.bs, p.In)
	}
}

// TestASCIIViewReads checks that every read of the library answers the same on the ASCII view as on
// the decoded input: the characters, the texts, the line starts and the comparisons of characters
// and literals, with the units they charge and the expectations they record.
func TestASCIIViewReads(t *testing.T) {
	const s = "ab\ncd\n\nE{x}\n"
	g := &grammar{Descs: []string{"a", "b", "c", "d", "e", "lit"}, Expectations: true}
	newParser := func(view bool) *Parser {
		p := &Parser{unit: sxirinput.CodePoints, Expectations: true}
		p.setGrammar(g)
		p.setSource(s, true, view)
		return p
	}
	v, d := newParser(true), newParser(false)
	if v.Asc == "" || d.Asc != "" {
		t.Fatal("the fixture does not have one parser of each view")
	}
	type read struct {
		r      rune
		size   int
		ok     bool
		end    int
		starts [4]bool
	}
	at := func(p *Parser, pos int) read {
		p.Pos = pos
		var x read
		x.r, x.size, x.ok = p.PeekOrdinary()
		r, size, ok := p.NextOrdinary()
		if r != x.r || size != x.size || ok != x.ok {
			t.Fatalf("NextOrdinary and PeekOrdinary differ at %d", pos)
		}
		r, size, ok = p.Peek()
		if r != x.r || size != x.size || ok != x.ok {
			t.Fatalf("Peek and PeekOrdinary differ at %d", pos)
		}
		_, _, x.end, _ = p.decodeChar()
		x.starts = [4]bool{p.AtLineStart(), p.AtLineStartOrdinary(), p.AtLineStartBatch(), p.AtLineStartBatchOrdinary()}
		return x
	}
	for pos := 0; pos <= len(s); pos++ {
		if a, b := at(v, pos), at(d, pos); a != b {
			t.Errorf("read at %d: view %+v, decoded %+v", pos, a, b)
		}
		for end := pos; end <= len(s); end++ {
			if a, b := v.Text(pos, end), d.Text(pos, end); a != b {
				t.Errorf("text %d..%d: view %q, decoded %q", pos, end, a, b)
			}
		}
		for _, want := range []rune{'a', 'b', '\n', 'e', 'E', '{', '日'} {
			for _, fold := range []bool{false, true} {
				v.Pos, d.Pos = pos, pos
				if a, b := v.HasCharOrdinary(want, fold), d.HasCharOrdinary(want, fold); a != b {
					t.Errorf("HasCharOrdinary(%q, %t) at %d: view %t, decoded %t", want, fold, pos, a, b)
				}
			}
		}
		for i, lit := range []string{"ab", "cd\n", "E{", "e{", "x}\n", "日"} {
			for _, fold := range []bool{false, true} {
				type match struct {
					ok       bool
					pos, far int
					units    uint64
					expected int
				}
				run := func(p *Parser) match {
					p.Pos, p.Units, p.farthest, p.exp = pos, 0, 0, p.exp[:0]
					var ok bool
					if fold {
						_, ok = p.MatchLiteralFoldOrdinary([]rune(lit), ExpID(i), false)
					} else {
						_, ok = p.MatchLiteralOrdinary([]rune(lit), lit, ExpID(i), false)
					}
					return match{ok, p.Pos, p.farthest, p.Units, len(p.exp)}
				}
				if a, b := run(v), run(d); a != b {
					t.Errorf("literal %q fold %t at %d: view %+v, decoded %+v", lit, fold, pos, a, b)
				}
			}
		}
	}
	for _, pos := range []int{0, 3, 7, len(s)} {
		a, b := v.MakeError(pos, nil), d.MakeError(pos, nil)
		if a.Pos != b.Pos || a.Line != b.Line || a.Col != b.Col {
			t.Errorf("error at %d: view %d:%d, decoded %d:%d", pos, a.Line, a.Col, b.Line, b.Col)
		}
	}
}

// TestASCIIViewHeldBytes checks that the memory a parse holds for its input under the ASCII view
// differs from the decoded input's by exactly the buffers the view leaves out: four bytes per code
// point and four per offset, len(s)+1 of them. parsing.md lets the counts depend on the generated
// artifact; the view is a setting of it.
func TestASCIIViewHeldBytes(t *testing.T) {
	const s = "{\"a\": [1, 2, 3]}"
	v, d := &Parser{unit: sxirinput.CodePoints}, &Parser{unit: sxirinput.CodePoints}
	v.setSource(s, true, true)
	d.setSource(s, true, false)
	if got, want := d.heldBytes()-v.heldBytes(), uint64(len(s))*4+uint64(len(s)+1)*4; got != want {
		t.Fatalf("held bytes differ by %d, want %d", got, want)
	}
}
