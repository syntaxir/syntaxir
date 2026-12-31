package libgo

// scratchKeepBytes bounds the scratch that a parser keeps for later parses when its parse ends: the
// memo slots and entries, the record of first calls, capture frames, working stacks, expectation
// buffers, the states of the run sites and the storage of the position index that the next parse reuses
// instead of allocating.
// The end of a parse clears what it keeps, so the bound also bounds the work between the end of the
// parse, a cancellation included, and its return, whatever the parse used: at the memory bandwidth of
// a current machine, well under a millisecond.
const scratchKeepBytes = 16 << 20

// keepBudget is what remains of scratchKeepBytes while a parser decides what it keeps. Each buffer
// is decided before it is cleared: a kept buffer is cleared only where the parse used it, and one that
// does not fit is dropped uncleared, for the collector, so that the end of a parse never clears
// storage that it then lets go.
type keepBudget struct{ left uint64 }

// newKeepBudget returns the whole budget of a parser that ends its parse.
func newKeepBudget() keepBudget { return keepBudget{left: scratchKeepBytes} }

// keep reports whether a buffer of n bytes fits what remains, and takes its bytes if it does.
func (b *keepBudget) keep(n uint64) bool {
	if n > b.left {
		return false
	}
	b.left -= n
	return true
}

// chunks returns how many of the first n chunks of size bytes each fit what remains, and takes
// their bytes: a chunked buffer keeps its leading chunks and drops the others.
func (b *keepBudget) chunks(n int, size uint64) int {
	if size == 0 {
		return n
	}
	k := min(uint64(n), b.left/size)
	b.left -= k * size
	return int(k)
}

// clearSpare clears the room of the stack s that it does not use, so that a stream keeps none of what it
// delivered, and returns s and its steps. A room of more than mapRoomKept elements and four times what s uses goes
// instead, so that a stack that was once deep costs one prune and not each later one: the elements that made the
// room pay for the copy of those in use.
func clearSpare[T any](s []T) ([]T, int) {
	if cap(s) > mapRoomKept && cap(s) > 4*len(s) {
		return append(make([]T, 0, len(s)), s...), len(s)
	}
	clear(s[len(s):cap(s)])
	return s, cap(s) - len(s)
}
