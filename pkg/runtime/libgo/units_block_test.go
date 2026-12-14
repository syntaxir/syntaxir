package libgo

import (
	"errors"
	"math/rand/v2"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// blockPair is a parser that counts in blocks and its shadow, which counts each event, over the same
// input: every step applies to both, and the counters must agree at every step.
type blockPair struct {
	block, event *Parser
}

func newBlockPair(src string, unit sxirinput.PositionUnit) blockPair {
	mk := func(block bool) *Parser {
		p := &Parser{g: &grammar{BlockUnits: block}}
		p.setSource(src, unit)
		p.startUnits(parseOptions{controls: true})
		return p
	}
	return blockPair{block: mk(true), event: mk(false)}
}

func (b blockPair) each(f func(p *Parser)) {
	f(b.block)
	f(b.event)
}

// TestBlockUnitsShadow runs random sequences of terminals, jumps and other events on a parser that
// counts in blocks and on one that counts each event: the counters agree after every step, on ASCII
// and on multi-byte input, in both position units.
func TestBlockUnitsShadow(t *testing.T) {
	inputs := []string{
		"abcdefghijklmnopqrstuvwxyz0123456789",
		"aé€😀b\xffc\xe2\x82d€é😀😀xyz",
	}
	for _, src := range inputs {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
			rng := rand.New(rand.NewPCG(1, uint64(len(src))))
			for range 200 {
				pair := newBlockPair(src, unit)
				if !pair.block.blockUnits || pair.event.blockUnits {
					t.Fatal("the grammar does not select the form of the counter")
				}
				for step := range 60 {
					switch rng.IntN(5) {
					case 0, 1: // a terminal over the next character
						if pair.block.Pos >= len(src) {
							continue
						}
						_, size, _ := pair.block.Peek()
						pair.each(func(p *Parser) {
							start := p.Pos
							p.Pos += size
							p.termUnits(start)
						})
					case 2: // a terminal of one character through its width
						if pair.block.Pos >= len(src) {
							continue
						}
						_, size, _ := pair.block.Peek()
						pair.each(func(p *Parser) {
							p.Pos += size
							p.termWidth(size)
						})
					case 3: // a move without input: back to a character boundary at or before the position
						to := rng.IntN(pair.block.Pos + 1)
						for to > 0 && !boundary(src, to) {
							to--
						}
						pair.each(func(p *Parser) { p.Jump(to) })
					case 4: // an event of fixed units
						n := uint64(rng.IntN(4))
						pair.each(func(p *Parser) { p.Units += n })
					}
					if b, e := pair.block.unitsNow(), pair.event.unitsNow(); b != e {
						t.Fatalf("%q (%v) step %d: block counter %d, per-event %d", src, unit, step, b, e)
					}
				}
			}
		}
	}
}

// boundary reports whether offset i of s starts a character as Peek decodes it.
func boundary(s string, i int) bool {
	if i >= len(s) {
		return true
	}
	return s[i]&0xc0 != 0x80
}

// TestBlockUnitsForwardJump checks that a move forward without input, the end of a memoized answer,
// counts nothing in blocks either.
func TestBlockUnitsForwardJump(t *testing.T) {
	pair := newBlockPair("aé€😀b", sxirinput.CodePoints)
	pair.each(func(p *Parser) {
		p.Units += 3
		p.Jump(len(p.Src))
	})
	if b, e := pair.block.unitsNow(), pair.event.unitsNow(); b != 3 || e != 3 {
		t.Fatalf("after a jump to the end: block counter %d, per-event %d, want 3", b, e)
	}
}

// TestBlockUnitsDemandInsideLiteral checks that the demand of a stream inside a literal compares the
// counter before the literal, which counts its input only when it has matched: the part matched so
// far, which the position of a parser that counts in blocks holds, does not stop the parse.
func TestBlockUnitsDemandInsideLiteral(t *testing.T) {
	const limit = 100
	mk := func() *Parser {
		p := &Parser{g: &grammar{BlockUnits: true}, Stream: &streamInput{}}
		p.setSource("", sxirinput.Bytes)
		p.startUnits(parseOptions{controls: true, unitsLimit: limit, unitsAdaptive: true})
		p.Units += limit - 2 // the events before the literal
		return p
	}
	demand := func(p *Parser) (err error) {
		defer func() {
			if r := recover(); r != nil {
				f, ok := r.(fatal)
				if !ok {
					panic(r)
				}
				err = f.err
			}
		}()
		p.unitsDemand(1)
		return nil
	}
	p := mk()
	lit := p.litBegin()
	p.Pos += 5 // the literal has matched 5 bytes and demands the next one
	if err := demand(p); err != nil {
		t.Fatalf("a demand inside a literal counts its matched part: %v", err)
	}
	p.litEnd(lit)
	if p.unitsNow() != limit+3 {
		t.Fatalf("counter %d after the literal, want %d", p.unitsNow(), limit+3)
	}
	// After the literal, the same demand sees its input. The demand above raised the limit, so the
	// parse starts again.
	p = mk()
	p.litEnd(p.litBegin())
	p.Pos += 5
	var le *sxirruntime.LimitError
	if err := demand(p); !errors.As(err, &le) || le.Used != limit+3 {
		t.Fatalf("a demand after the literal: %v, want a LimitError with Used %d", err, limit+3)
	}
}

// TestBlockUnitsReports checks that the report and the limit error of a parser that counts in blocks
// give the counter, not its base.
func TestBlockUnitsReports(t *testing.T) {
	var out uint64
	p := &Parser{g: &grammar{BlockUnits: true}}
	p.setSource("abcdef", sxirinput.Bytes)
	p.startUnits(parseOptions{controls: true, unitsLimit: 4, computeOut: &out})
	p.Pos = 6
	p.termUnits(0)
	p.reportUnits()
	if out != 6 {
		t.Fatalf("report %d, want 6", out)
	}
	defer func() {
		f, _ := recover().(fatal)
		var le *sxirruntime.LimitError
		if !errors.As(f.err, &le) || le.Used != 6 || le.Limit != 4 {
			t.Fatalf("limit error %v, want Used 6 of 4", f.err)
		}
	}()
	if !p.unitsOver() {
		t.Fatal("the check does not see the input in the position")
	}
	p.PollUnits()
	t.Fatal("the poll did not stop the parse")
}

// TestBlockUnitsFailedLiteral checks that a literal that fails after matching part of its input counts
// nothing in blocks either, when the parse then moves back to its start: a case-insensitive literal
// leaves the position where its comparison failed.
func TestBlockUnitsFailedLiteral(t *testing.T) {
	for _, unit := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
		pair := newBlockPair("NOx", unit)
		pair.each(func(p *Parser) {
			if _, ok := p.MatchLiteralFoldLogical([]rune("not"), 0, false); ok {
				t.Fatal("the literal matched")
			}
			p.Jump(0)
			if _, ok := p.MatchLiteralLogical([]rune("NOy"), "NOy", 0, false); ok {
				t.Fatal("the literal matched")
			}
			p.Jump(0)
		})
		if b, e := pair.block.unitsNow(), pair.event.unitsNow(); b != e || e != 0 {
			t.Fatalf("%v: block counter %d, per-event %d, want 0", unit, b, e)
		}
	}
}
