package vm

import (
	"slices"
	"unsafe"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime/value"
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

// MinRegChunkBytes is the least number of bytes of a chunk of a bank. The first chunk of each bank,
// which a Document keeps between parses, is sized for the body that first takes it, so it holds at
// most MinRegChunkBytes bytes or the slots of the largest Flow body of the module in the bank,
// whichever is more.
const MinRegChunkBytes = 4 << 10

// bank is a stack of the slots of one type of the register files of the Flow bodies that a VM runs,
// in either model, one above the other as the calls nest, so that a call takes its slots without
// allocating them. It is a list of chunks that never move: a file stays where it is while the calls
// it makes push theirs, and while it runs, whatever the primitives it calls do to the stack
// (Machine.ClearInactive).
//
// The files are pushed and released in the order of the calls, so a file's release needs only its
// size: a file is either in the chunk in use, below the top, or the first file of that chunk, which
// next took for it because the chunk below had no room (prev). Every file in use has at least one
// slot, so the top of a chunk above the first is never 0.
type bank[T any] struct {
	chunks [][]T
	prev   []int32 // prev[i] is the top of chunk i when chunk i+1 was taken
	c      []T     // the chunk in use, chunks[cur] (nil before the first push)
	cur    int     // the chunk in use
	top    int     // the first free slot of the chunk in use
}

// push returns a file of n slots above the files in use: an empty file, which changes nothing, if n
// is 0. The slots hold what the last files there held: a body reads no register before it writes it
// (bytecode.Flow.Unassigned).
func (b *bank[T]) push(n int) []T {
	b.room(n)
	return b.take(n)
}

// room makes the chunk in use one that has room for a file of n slots above the files in use.
func (b *bank[T]) room(n int) {
	if b.top+n > len(b.c) {
		b.next(n)
	}
}

// take returns a file of n slots above the files in use, in the chunk in use, which has room for it
// (room).
func (b *bank[T]) take(n int) []T {
	top := b.top
	b.top += n
	return b.c[top:b.top:b.top]
}

// next moves to a chunk that holds n slots, above the chunk in use if there is one.
//
//go:noinline
func (b *bank[T]) next(n int) {
	below := b.top
	if len(b.chunks) > 0 {
		b.cur++
	}
	for b.cur < len(b.chunks) && len(b.chunks[b.cur]) < n {
		b.chunks = slices.Delete(b.chunks, b.cur, b.cur+1) // too small for this file
		b.prev = slices.Delete(b.prev, b.cur-1, b.cur)
	}
	if b.cur == len(b.chunks) {
		b.chunks = append(b.chunks, make([]T, max(n, MinRegChunkBytes/int(unsafe.Sizeof(*new(T))))))
		if b.cur > 0 {
			b.prev = append(b.prev, 0)
		}
	}
	if b.cur > 0 {
		b.prev[b.cur-1] = int32(below)
	}
	b.c, b.top = b.chunks[b.cur], 0
}

// start gives the empty bank a first chunk of n slots.
func (b *bank[T]) start(n int) {
	b.c = make([]T, n)
	b.chunks, b.prev = [][]T{b.c}, nil
}

// release returns the file of n slots on top of the bank, the last that push returned and the bank
// still holds; it does nothing if n is 0.
func (b *bank[T]) release(n int) {
	b.top -= n
	if b.top == 0 && b.cur > 0 {
		b.back()
	}
}

// back returns to the chunk below the one in use, whose first file was just released.
//
//go:noinline
func (b *bank[T]) back() {
	b.cur--
	b.top = int(b.prev[b.cur])
	b.c = b.chunks[b.cur]
}

// clearInactive clears the slots above the files in use, so that they keep no value of a finished
// call alive, and lets go of the chunks above the chunk in use.
func (b *bank[T]) clearInactive() {
	if len(b.chunks) == 0 {
		return
	}
	clear(b.c[b.top:])
	clear(b.chunks[b.cur+1:])
	b.chunks = b.chunks[:b.cur+1]
	b.prev = b.prev[:b.cur]
}

// drop empties the bank for the next parse. It keeps the first chunk, cleared so that it keeps no
// value alive, and lets the others go, so that a parse whose calls nested deeply leaves no large
// stack behind.
func (b *bank[T]) drop() {
	b.c = nil
	if len(b.chunks) > 0 {
		clear(b.chunks[0])
		clear(b.chunks[1:])
		b.chunks, b.prev, b.c = b.chunks[:1], b.prev[:0], b.chunks[0]
	}
	b.cur, b.top = 0, 0
}

// bytes returns the bytes the bank holds.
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
	nodes  bank[*value.Node]
	vals   bank[[]*value.Node]
	texts  bank[string]
	marks  bank[state.Mark]
	xmarks bank[state.ExpMark]
	exps   bank[[]state.ExpID]
	frames bank[*state.Frame]
	errs   bank[*value.SyntaxError]
	runs   bank[*state.RunState]
}

// push takes the register file of the body xf for the run fr: its slots in each bank it uses. The
// slices of fr for the banks it does not use stay as they are: the body reads none of them.
func (s *regFiles) push(fr *flowRun, xf *xflow) {
	if n := int(xf.n[bankWord]); n != 0 {
		s.words.room(n)
		fr.w = s.words.take(n)
	}
	if n := int(xf.n[bankNode]); n != 0 {
		s.nodes.room(n)
		fr.n = s.nodes.take(n)
	}
	if n := int(xf.n[bankVals]); n != 0 {
		s.vals.room(n)
		fr.v = s.vals.take(n)
	}
	if n := int(xf.n[bankText]); n != 0 {
		s.texts.room(n)
		fr.t = s.texts.take(n)
	}
	if n := int(xf.n[bankMark]); n != 0 {
		s.marks.room(n)
		fr.m = s.marks.take(n)
	}
	if n := int(xf.n[bankXMark]); n != 0 {
		s.xmarks.room(n)
		fr.x = s.xmarks.take(n)
	}
	if n := int(xf.n[bankExps]); n != 0 {
		s.exps.room(n)
		fr.e = s.exps.take(n)
	}
	if n := int(xf.n[bankFrame]); n != 0 {
		s.frames.room(n)
		fr.f = s.frames.take(n)
	}
	if n := int(xf.n[bankError]); n != 0 {
		s.errs.room(n)
		fr.y = s.errs.take(n)
	}
	if n := int(xf.n[bankRun]); n != 0 {
		s.runs.room(n)
		fr.u = s.runs.take(n)
	}
}

// release returns the register file of the body xf, on top of the banks, that push took.
func (s *regFiles) release(xf *xflow) {
	if n := int(xf.n[bankWord]); n != 0 {
		s.words.release(n)
	}
	if n := int(xf.n[bankNode]); n != 0 {
		s.nodes.release(n)
	}
	if n := int(xf.n[bankVals]); n != 0 {
		s.vals.release(n)
	}
	if n := int(xf.n[bankText]); n != 0 {
		s.texts.release(n)
	}
	if n := int(xf.n[bankMark]); n != 0 {
		s.marks.release(n)
	}
	if n := int(xf.n[bankXMark]); n != 0 {
		s.xmarks.release(n)
	}
	if n := int(xf.n[bankExps]); n != 0 {
		s.exps.release(n)
	}
	if n := int(xf.n[bankFrame]); n != 0 {
		s.frames.release(n)
	}
	if n := int(xf.n[bankError]); n != 0 {
		s.errs.release(n)
	}
	if n := int(xf.n[bankRun]); n != 0 {
		s.runs.release(n)
	}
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

// bytes returns the bytes the banks hold.
func (s *regFiles) bytes() uint64 {
	return s.words.bytes() + s.nodes.bytes() + s.vals.bytes() + s.texts.bytes() + s.marks.bytes() +
		s.xmarks.bytes() + s.exps.bytes() + s.frames.bytes() + s.errs.bytes() + s.runs.bytes()
}

// held returns the number of slots of the first chunks of the banks that hold a value that keeps
// memory alive: any but the zero value, in every bank but that of the words, which hold none.
func (s *regFiles) held() int {
	return s.nodes.held(func(v **value.Node) bool { return *v == nil }) +
		s.vals.held(func(v *[]*value.Node) bool { return *v == nil }) +
		s.texts.held(func(v *string) bool { return *v == "" }) +
		s.marks.held(func(v *state.Mark) bool { return *v == state.Mark{} }) +
		s.xmarks.held(func(v *state.ExpMark) bool { return *v == state.ExpMark{} }) +
		s.exps.held(func(v *[]state.ExpID) bool { return *v == nil }) +
		s.frames.held(func(v **state.Frame) bool { return *v == nil }) +
		s.errs.held(func(v **value.SyntaxError) bool { return *v == nil }) +
		s.runs.held(func(v **state.RunState) bool { return *v == nil })
}
