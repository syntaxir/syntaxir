package libgo

// stackPeaks holds, for each working stack of a parse, the most elements that it has held at once
// (spec/runtime/parsing.md#memory-limit): the memory count holds a working stack at that high-water
// mark, at the size of its elements, never at the capacity that appending left it with, so that the
// count depends on what the parse held and not on how its slices grew or what an earlier parse left in
// a reused parser. A stack shrinks only where the parse truncates it, which records its length first
// (cutStack), and the count records the length of each stack when it reads them (notePeak), so the mark is
// the most that the stack held. walks is the high-water mark of the bytes of the walks in progress, as
// one stack (walkBytes). The fields that a parser has no stack for stay 0.
type stackPeaks struct {
	kids, saved, created, recovered, trail, exp, gamma, seedReadLog int
	frames, deps, looks, obsGuard, ctxs, keptSeedResults            int
	path                                                            int
	walks                                                           uint64
}

// cutStack returns the stack s truncated to n elements, after recording its length in the high-water mark
// *peak.
func cutStack[T any](peak *int, s []T, n int) []T {
	if len(s) > n {
		*peak = max(*peak, len(s))
	}
	return s[:n]
}

// notePeak records the length of the stack s in the high-water mark *peak and returns the mark.
func notePeak[T any](peak *int, s []T) uint64 {
	*peak = max(*peak, len(s))
	return uint64(*peak)
}
