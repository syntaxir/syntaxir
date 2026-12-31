package libgo

// memoGap is the gap of the slots of a Document's memo table: the slots [gap, gap+gapLen) hold no
// position, so that an edit moves only the slots between the gap and the edit, and the positions after
// the gap sit gapLen slots further on. A table without edits has an empty gap at 0.
type memoGap struct{ gap, gapLen int }

// slot returns the index of the slot of position pos. The receiver is a value: the wrappers that look up and
// store by position (TParser.memoGet, TParser.memoPut, memoTable.put) are inlined only with it.
func (g memoGap) slot(pos int) int {
	if pos >= g.gap {
		pos += g.gapLen
	}
	return pos
}

// moveGap applies the positions of an edit to the slots of a table with the gap g: the slots of the
// positions [start, end) are replaced by end-start+delta empty slots, which the gap gives or takes, and
// the slots of the positions from end on follow them. The caller empties the slots of the positions
// [start, end] first. It returns the slots, which it grows when the gap is too narrow, with room for
// later insertions, and the number of slots it added. An edit after every slot of the table moves no
// slot: the positions after it have none yet, so an edit of a table that holds nothing there costs
// nothing.
func moveGap[E any](g *memoGap, slots []*E, start, end, delta int) ([]*E, int) {
	if start >= len(slots)-g.gapLen {
		return slots, 0
	}
	added := 0
	if end+g.gapLen >= len(slots) { // room for position end, where an entry kept at start may go
		added = end + g.gapLen + 1 - len(slots)
		slots = append(slots, make([]*E, added)...)
	}
	// Move the gap to start and take [start, end) into it.
	switch {
	case g.gap > start:
		copy(slots[start+g.gapLen:g.gap+g.gapLen], slots[start:g.gap])
		clear(slots[start:min(g.gap, start+g.gapLen)])
	case g.gap < start:
		copy(slots[g.gap:start], slots[g.gap+g.gapLen:start+g.gapLen])
		clear(slots[max(start, g.gap+g.gapLen) : start+g.gapLen])
	}
	g.gap = start
	g.gapLen += end - start
	n := end - start + delta
	if n > g.gapLen {
		// Widen the gap, with room for later insertions.
		more := n - g.gapLen + max(1024, len(slots)/16)
		added += more
		grown := make([]*E, len(slots)+more)
		copy(grown, slots[:g.gap])
		copy(grown[g.gap+g.gapLen+more:], slots[g.gap+g.gapLen:])
		slots, g.gapLen = grown, g.gapLen+more
	}
	// Give the new positions from the gap.
	g.gap += n
	g.gapLen -= n
	return slots, added
}
