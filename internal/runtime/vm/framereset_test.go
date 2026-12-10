package vm

import (
	"reflect"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// runFrame sets every field of f that a run of the body xf sets: the files and saved tops of the
// banks it uses, the state of a plain call and the scalar fields.
func runFrame(regs *regFiles, f *flowFrame, xf *xflow) {
	f.r, f.run.xf, f.run.committed = &state.Rule{}, xf, true
	regs.take(&f.run, xf, &f.mark)
	f.started, f.call = true, true
	f.plain = plainCall{inv: state.InvokeState{Start: 3, Trail: 2}, rec: 1, missing: 1}
	f.run.pc, f.run.res, f.run.ok, f.run.anchors = 7, &valueimpl.Node{}, true, 2
}

// TestFrameResetByUse checks that releasing a frame returns it to zero for bodies that use different
// banks, also when the frame ran a body that uses banks the next body does not, so that no run of a
// frame from the pool sees the files of an earlier run (mechanism G370).
func TestFrameResetByUse(t *testing.T) {
	var regs regFiles
	bodies := []*xflow{
		usesFlow(bankUse{bankWord, 3}, bankUse{bankNode, 2}, bankUse{bankVals, 1}, bankUse{bankText, 1}, bankUse{bankMark, 2}),
		usesFlow(bankUse{bankXMark, 1}, bankUse{bankExps, 1}, bankUse{bankFrame, 1}, bankUse{bankError, 1}, bankUse{bankRun, 1}),
		usesFlow(bankUse{bankWord, 1}),
		usesFlow(),
	}
	var f flowFrame
	for i, xf := range bodies {
		runFrame(&regs, &f, xf)
		regs.leave(xf, &f.mark)
		f.release()
		if !reflect.ValueOf(f).IsZero() {
			t.Fatalf("body %d: the released frame is not zero: %+v", i, f)
		}
	}
}

// TestFrameResetMissed checks a mutant reset that misses a field the run set, here the file of a
// bank whose use the body forgets: the reference build stops at the release, and with the mechanism
// the frame keeps the file, which the zero check of TestFrameResetByUse finds.
func TestFrameResetMissed(t *testing.T) {
	var regs regFiles
	took := usesFlow(bankUse{bankWord, 1}, bankUse{bankNode, 2})
	var f flowFrame
	runFrame(&regs, &f, took)
	regs.leave(took, &f.mark)
	f.run.xf = usesFlow(bankUse{bankWord, 1}) // forgets the node files it took
	defer func() {
		x := recover()
		if !frameResetByUse {
			if s, _ := x.(string); !strings.Contains(s, "is not zero after its reset by use") {
				t.Errorf("the reference build releases the mutant frame with %v", x)
			}
			return
		}
		if x != nil {
			t.Fatalf("the mechanism does not check the release: %v", x)
		}
		if f.run.n == nil || reflect.ValueOf(f).IsZero() {
			t.Errorf("the mutant release cleared the node files it does not know of")
		}
	}()
	f.release()
}
