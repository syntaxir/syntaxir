package state

import (
	"testing"
	"unsafe"
)

// The VMs allocate one RunState for each run that they start, and a first parse of a long document
// starts hundreds of thousands, so its size is a cost of every parse of a Document. It stays within the
// size class of 288 bytes that it had before the old run was kept in a tree: the state that only a run
// that took an old run over needs is in runOld, which the run allocates when it takes one over.
func TestRunStateStaysSmallWithoutAnOldRun(t *testing.T) {
	if got := unsafe.Sizeof(RunState{}); got > 288 {
		t.Fatalf("RunState is %d bytes; the state of the old run belongs in runOld", got)
	}
	var r RunState
	if r.OldLen() != 0 || r.old != nil {
		t.Fatalf("a new run has an old run: %d elements, %v", r.OldLen(), r.old)
	}
}
