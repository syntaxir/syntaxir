package vm

import (
	"fmt"
	"slices"
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// The registers of a Flow body live in banks, one for each type of storage (bytecode.FlowType): a
// register has a slot in the bank of each type that it holds somewhere in the body (xflow), so that
// no value is boxed to be stored.
const (
	bankWord  = iota // int, bool (0 or 1) and rune
	bankNode         // node
	bankVals         // vals
	bankText         // text
	bankMark         // mark
	bankXMark        // expmark
	bankExps         // expids
	bankFrame        // frame
	bankError        // error
	bankRun          // run
	numBanks
)

// bankOf returns the bank of the registers of type t, or -1 for the null value, which has none.
func bankOf(t bytecode.FlowType) int {
	switch t {
	case bytecode.FlowTInt, bytecode.FlowTBool, bytecode.FlowTRune:
		return bankWord
	case bytecode.FlowTNode:
		return bankNode
	case bytecode.FlowTVals:
		return bankVals
	case bytecode.FlowTText:
		return bankText
	case bytecode.FlowTMark:
		return bankMark
	case bytecode.FlowTExpMark:
		return bankXMark
	case bytecode.FlowTExpIDs:
		return bankExps
	case bytecode.FlowTFrame:
		return bankFrame
	case bytecode.FlowTError:
		return bankError
	case bytecode.FlowTRun:
		return bankRun
	}
	return -1
}

// MinRegChunkBytes is the space that the smallest chunk of a bank fills with whole slots: a chunk
// holds MinRegChunkBytes divided by the size of a slot, rounded down, or the slots of the file that
// takes it, whichever is more. The first chunk of each bank, which a Document keeps between parses,
// is sized for the body that first takes it, so it holds at most MinRegChunkBytes bytes or the slots
// of the largest Flow body of the module in the bank, whichever is more.
const MinRegChunkBytes = 4 << 10

// bank is a stack of the slots of one type of the register files of the Flow bodies that a VM runs,
// in either model, one above the other as the calls nest, so that a call takes its slots without
// allocating them. It is a list of chunks that never move: a file stays where it is while the calls
// it makes push theirs, and while it runs, whatever the primitives it calls do to the stack
// (Machine.ClearInactive).
type bank[T any] struct {
	chunks [][]T
	cur    int // the chunk the next file is taken from
	top    int // the first free slot of the chunk cur
	// high is the most slots of the chunk cur in use at once since the bank moved to it or cleared it
	// (clearInactive), so that a push records the high-water mark of the bank without counting its slots.
	high int
	// dirty is the end of the slots of the chunk cur that may hold the values of files that high does not
	// know: those of the time before the bank moved to it.
	dirty int
	// tops are the slots in use of the chunks before cur, below is their sum, and peak is the most slots
	// in use at once, but for what below and high have reached since the bank moved to the chunk cur
	// (peakSlots).
	tops        []int
	below, peak int
}

// bankTop is the top of a bank, which release returns to.
type bankTop struct{ cur, top int32 }

func (b *bank[T]) mark() bankTop { return bankTop{int32(b.cur), int32(b.top)} }

// push returns a file of n slots above the files in use. The slots hold what the last files there
// held: a body reads no register before it writes it (bytecode.Flow.Unassigned).
func (b *bank[T]) push(n int) []T {
	if len(b.chunks) == 0 || b.top+n > len(b.chunks[b.cur]) {
		b.next(n)
	}
	f := b.chunks[b.cur][b.top : b.top+n : b.top+n]
	b.top += n
	b.high = max(b.high, b.top)
	return f
}

// peakSlots returns the high-water mark of the bank: the most slots that the files had in use at once
// since the parse began, whatever chunks hold them. The slots that a file leaves free at the end of a
// chunk that is too small for the next one are not in use.
func (b *bank[T]) peakSlots() int { return max(b.peak, b.below+b.high) }

// next moves to a chunk that holds n slots.
func (b *bank[T]) next(n int) {
	b.peak = b.peakSlots()
	if len(b.chunks) > 0 {
		b.tops = append(b.tops, b.top)
		b.below += b.top
		b.cur++
	}
	for b.cur < len(b.chunks) && len(b.chunks[b.cur]) < n {
		b.chunks = slices.Delete(b.chunks, b.cur, b.cur+1) // too small for this file
	}
	if b.cur == len(b.chunks) {
		b.chunks = append(b.chunks, make([]T, max(n, MinRegChunkBytes/int(unsafe.Sizeof(*new(T))))))
	}
	b.top, b.high, b.dirty = 0, 0, len(b.chunks[b.cur]) // a chunk taken again may hold the values of earlier files
}

// release returns the bank to the mark m, taken before the files above it were pushed.
func (b *bank[T]) release(m bankTop) {
	if int(m.cur) != b.cur {
		b.peak = b.peakSlots()
		for _, n := range b.tops[m.cur:] {
			b.below -= n
		}
		b.tops = b.tops[:m.cur]
		b.high, b.dirty = int(m.top), len(b.chunks[m.cur]) // the files of chunk m.cur above m.top are unknown
	}
	b.cur, b.top = int(m.cur), int(m.top)
}

// clearInactive clears the slots above the files in use, so that they keep no value of a finished
// call alive, and lets go of the chunks above the chunk in use.
func (b *bank[T]) clearInactive() {
	if len(b.chunks) == 0 {
		return
	}
	clear(b.chunks[b.cur][b.top:max(b.high, b.dirty)])
	b.peak = b.peakSlots()
	b.high, b.dirty = b.top, 0
	clear(b.chunks[b.cur+1:])
	b.chunks = b.chunks[:b.cur+1]
}

// drop empties the bank for the next parse. It keeps the first chunk, cleared so that it keeps no
// value alive, and lets the others go, so that a parse whose calls nested deeply leaves no large
// stack behind.
func (b *bank[T]) drop() {
	if len(b.chunks) > 0 {
		clear(b.chunks[0])
		clear(b.chunks[1:])
		b.chunks = b.chunks[:1]
	}
	*b = bank[T]{chunks: b.chunks, tops: b.tops[:0]}
}

// peakBytes returns the bytes of the most slots that the files had in use at once (peakSlots).
func (b *bank[T]) peakBytes() uint64 {
	return uint64(b.peakSlots()) * uint64(unsafe.Sizeof(*new(T)))
}

// bytes returns the bytes of the chunks of the bank.
func (b *bank[T]) bytes() uint64 {
	var n int
	for _, c := range b.chunks {
		n += len(c)
	}
	return uint64(n) * uint64(unsafe.Sizeof(*new(T)))
}

// held returns the number of slots of the first chunk that hold a value other than the zero value.
func (b *bank[T]) held(zero func(*T) bool) int {
	n := 0
	if len(b.chunks) > 0 {
		for i := range b.chunks[0] {
			if !zero(&b.chunks[0][i]) {
				n++
			}
		}
	}
	return n
}

// regFiles holds the banks of the register files of the running Flow bodies.
type regFiles struct {
	words  bank[int]
	nodes  bank[*valueimpl.Node]
	vals   bank[[]*valueimpl.Node]
	texts  bank[string]
	marks  bank[state.Mark]
	xmarks bank[state.ExpMark]
	exps   bank[[]state.ExpID]
	frames bank[*state.Frame]
	errs   bank[*value.SyntaxError]
	runs   bank[*state.RunState]
}

// regMark is the top of every bank of a regFiles, which release returns to.
type regMark [numBanks]bankTop

func (s *regFiles) mark() regMark {
	return regMark{
		s.words.mark(), s.nodes.mark(), s.vals.mark(), s.texts.mark(), s.marks.mark(),
		s.xmarks.mark(), s.exps.mark(), s.frames.mark(), s.errs.mark(), s.runs.mark(),
	}
}

// take takes the register file of the body xf for the run fr, its slots in the banks it uses, and
// writes to m the tops that leave returns the banks to when the run ends. With usedBankMarks it
// writes the tops of the banks that xf uses only, each of which xf.uses names once (decodeFlow), so
// that no top is taken twice; the reference build writes the tops of every bank.
func (s *regFiles) take(fr *flowRun, xf *xflow, m *regMark) {
	if !usedBankMarks {
		*m = s.mark()
		s.push(fr, xf)
		return
	}
	for _, u := range xf.uses {
		switch u.bank {
		case bankWord:
			m[bankWord] = s.words.mark()
			fr.w = s.words.push(u.n)
		case bankNode:
			m[bankNode] = s.nodes.mark()
			fr.n = s.nodes.push(u.n)
		case bankVals:
			m[bankVals] = s.vals.mark()
			fr.v = s.vals.push(u.n)
		case bankText:
			m[bankText] = s.texts.mark()
			fr.t = s.texts.push(u.n)
		case bankMark:
			m[bankMark] = s.marks.mark()
			fr.m = s.marks.push(u.n)
		case bankXMark:
			m[bankXMark] = s.xmarks.mark()
			fr.x = s.xmarks.push(u.n)
		case bankExps:
			m[bankExps] = s.exps.mark()
			fr.e = s.exps.push(u.n)
		case bankFrame:
			m[bankFrame] = s.frames.mark()
			fr.f = s.frames.push(u.n)
		case bankError:
			m[bankError] = s.errs.mark()
			fr.y = s.errs.push(u.n)
		case bankRun:
			m[bankRun] = s.runs.mark()
			fr.u = s.runs.push(u.n)
		}
	}
}

// leave returns the banks to the tops m that take wrote for a run of the body xf. With
// usedBankMarks it returns the banks that xf uses only: the runs nest, and each returns the banks
// it took from before the run that called it returns its own, so every other bank is already at
// its top when the run ends. The reference build checks that it is (unusedAtMarks) and then returns
// every bank to its top.
func (s *regFiles) leave(xf *xflow, m *regMark) {
	if !usedBankMarks {
		if b, ok := s.unusedAtMarks(xf, m); !ok {
			panic(fmt.Sprintf("internal error: vm: bank %d, which the ending body does not use, is not at its top when the body ends", b))
		}
		s.release(m)
		return
	}
	for _, u := range xf.uses {
		switch u.bank {
		case bankWord:
			s.words.release(m[bankWord])
		case bankNode:
			s.nodes.release(m[bankNode])
		case bankVals:
			s.vals.release(m[bankVals])
		case bankText:
			s.texts.release(m[bankText])
		case bankMark:
			s.marks.release(m[bankMark])
		case bankXMark:
			s.xmarks.release(m[bankXMark])
		case bankExps:
			s.exps.release(m[bankExps])
		case bankFrame:
			s.frames.release(m[bankFrame])
		case bankError:
			s.errs.release(m[bankError])
		case bankRun:
			s.runs.release(m[bankRun])
		}
	}
}

// unusedAtMarks reports whether every bank that the body xf does not use is at its top in m, and
// the first bank that is not.
func (s *regFiles) unusedAtMarks(xf *xflow, m *regMark) (int, bool) {
	now := s.mark()
	for b := range numBanks {
		if xf.mask&(1<<b) == 0 && now[b] != m[b] {
			return b, false
		}
	}
	return -1, true
}

// dropFiles clears the files of the banks that the body xf uses, which push set for the run fr.
func (fr *flowRun) dropFiles(xf *xflow) {
	for _, u := range xf.uses {
		switch u.bank {
		case bankWord:
			fr.w = nil
		case bankNode:
			fr.n = nil
		case bankVals:
			fr.v = nil
		case bankText:
			fr.t = nil
		case bankMark:
			fr.m = nil
		case bankXMark:
			fr.x = nil
		case bankExps:
			fr.e = nil
		case bankFrame:
			fr.f = nil
		case bankError:
			fr.y = nil
		case bankRun:
			fr.u = nil
		}
	}
}

// push takes the register file of the body xf for the run fr, its slots in the banks it uses.
func (s *regFiles) push(fr *flowRun, xf *xflow) {
	for _, u := range xf.uses {
		switch u.bank {
		case bankWord:
			fr.w = s.words.push(u.n)
		case bankNode:
			fr.n = s.nodes.push(u.n)
		case bankVals:
			fr.v = s.vals.push(u.n)
		case bankText:
			fr.t = s.texts.push(u.n)
		case bankMark:
			fr.m = s.marks.push(u.n)
		case bankXMark:
			fr.x = s.xmarks.push(u.n)
		case bankExps:
			fr.e = s.exps.push(u.n)
		case bankFrame:
			fr.f = s.frames.push(u.n)
		case bankError:
			fr.y = s.errs.push(u.n)
		case bankRun:
			fr.u = s.runs.push(u.n)
		}
	}
}

// release returns every bank to the mark m, taken before the files above it were pushed.
func (s *regFiles) release(m *regMark) {
	s.words.release(m[bankWord])
	s.nodes.release(m[bankNode])
	s.vals.release(m[bankVals])
	s.texts.release(m[bankText])
	s.marks.release(m[bankMark])
	s.xmarks.release(m[bankXMark])
	s.exps.release(m[bankExps])
	s.frames.release(m[bankFrame])
	s.errs.release(m[bankError])
	s.runs.release(m[bankRun])
}

// clearInactive clears the slots above the files in use and lets go of the chunks above those in
// use (bank.clearInactive).
func (s *regFiles) clearInactive() {
	s.words.clearInactive()
	s.nodes.clearInactive()
	s.vals.clearInactive()
	s.texts.clearInactive()
	s.marks.clearInactive()
	s.xmarks.clearInactive()
	s.exps.clearInactive()
	s.frames.clearInactive()
	s.errs.clearInactive()
	s.runs.clearInactive()
}

// drop empties the banks for the next parse, keeping the first chunk of each (bank.drop).
func (s *regFiles) drop() {
	s.words.drop()
	s.nodes.drop()
	s.vals.drop()
	s.texts.drop()
	s.marks.drop()
	s.xmarks.drop()
	s.exps.drop()
	s.frames.drop()
	s.errs.drop()
	s.runs.drop()
}

// peakBytes returns the bytes of the most slots that the files had in use at once in each bank, a
// working stack of the memory count.
func (s *regFiles) peakBytes() uint64 {
	return s.words.peakBytes() + s.nodes.peakBytes() + s.vals.peakBytes() + s.texts.peakBytes() + s.marks.peakBytes() +
		s.xmarks.peakBytes() + s.exps.peakBytes() + s.frames.peakBytes() + s.errs.peakBytes() + s.runs.peakBytes()
}

// bytes returns the bytes of the chunks of the banks.
func (s *regFiles) bytes() uint64 {
	return s.words.bytes() + s.nodes.bytes() + s.vals.bytes() + s.texts.bytes() + s.marks.bytes() +
		s.xmarks.bytes() + s.exps.bytes() + s.frames.bytes() + s.errs.bytes() + s.runs.bytes()
}

// held returns the number of slots of the first chunks of the banks that hold a value that keeps
// memory alive: any but the zero value, in every bank but that of the words, which hold none.
func (s *regFiles) held() int {
	return s.nodes.held(func(v **valueimpl.Node) bool { return *v == nil }) +
		s.vals.held(func(v *[]*valueimpl.Node) bool { return *v == nil }) +
		s.texts.held(func(v *string) bool { return *v == "" }) +
		s.marks.held(func(v *state.Mark) bool { return *v == state.Mark{} }) +
		s.xmarks.held(func(v *state.ExpMark) bool { return *v == state.ExpMark{} }) +
		s.exps.held(func(v *[]state.ExpID) bool { return *v == nil }) +
		s.frames.held(func(v **state.Frame) bool { return *v == nil }) +
		s.errs.held(func(v **value.SyntaxError) bool { return *v == nil }) +
		s.runs.held(func(v **state.RunState) bool { return *v == nil })
}
