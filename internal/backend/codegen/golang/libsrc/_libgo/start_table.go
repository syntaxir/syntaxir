package libgo

// The start table of the threshold policy of the rules that call no rule (spec/runtime/parsing.md,
// Evaluations of Rules), shared with the engine.

// thresholdUnits is the number of position units past its start at which the end of a repetition
// without an upper bound or of the skip of a #recover, where they consumed input, or of an operand or
// an operator application makes the evaluation of a threshold rule long, so that it stores a threshold
// entry. It decides the charged units, so every backend uses the same value and no option changes it;
// it equals ref.ThresholdUnits of the reference model.
const thresholdUnits = 16

// startTable is the start table: one bit for each position unit of the input that the parse holds, set
// where a threshold entry was stored. A parse that stored none has no table.
type startTable struct {
	// on reports that the parse stored a threshold entry, so that it has a table.
	on bool
	// base is the position of the first bit of words, a multiple of 64; words holds the bits from
	// there to the last marked position, and the bits past it are clear.
	base  int
	words []uint64
}

// marked reports whether the table marks pos.
func (t *startTable) marked(pos int) bool {
	i := pos - t.base
	w := uint(i) >> 6 // a position before the base is past every word
	return w < uint(len(t.words)) && t.words[w]&(1<<(uint(i)&63)) != 0
}

// mark marks pos, a position that the input whose held units are those of [floor, loaded) holds; the
// first mark takes the table into use, with the words of the whole input if whole reports that the
// parse has it, and otherwise the words grow with the positions marked. A position before the floor is
// one that the parse dropped, and its mark is not kept: a stream makes no later call there, and a
// reader parse of the engine keeps the marks that it still needs in its anchors.
func (t *startTable) mark(pos, floor, loaded int, whole bool) {
	if !t.on {
		t.on, t.base = true, floor&^63
		if whole {
			// The parse has its whole input: the table takes its words at once.
			t.words = make([]uint64, (loaded-t.base)>>6+1)
		}
	}
	if pos < floor {
		return
	}
	w := (pos - t.base) >> 6
	if w >= len(t.words) {
		t.words = append(t.words, make([]uint64, w+1-len(t.words))...)
	}
	t.words[w] |= 1 << (uint(pos-t.base) & 63)
}

// drop drops the bits of the positions before floor, the first unit that the input still holds.
func (t *startTable) drop(floor int) {
	k := (floor - t.base) >> 6
	if !t.on || k <= 0 {
		return
	}
	t.words = t.words[:copy(t.words, t.words[min(k, len(t.words)):])]
	t.base += k << 6
}

// bytes returns the bytes that Memory counts for the table of an input that holds the units of
// [floor, loaded): one for each eight of them, rounded up, from the first store of a threshold entry
// on, whatever the words in use.
func (t *startTable) bytes(floor, loaded int) uint64 {
	if !t.on {
		return 0
	}
	return uint64(loaded-floor+7) / 8
}
