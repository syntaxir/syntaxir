package common_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/internal/testing/tsconformtest"
)

// The capture frames of the conformance suite on the TypeScript library. The library has no
// missing-token record, so the suite is the one without it (conform.FrameSuiteOps(false)).

func tsFrameRun(r tsconformtest.Runner, f tsconformtest.Family, s conform.Suite, seeds, n int) tsConformResult {
	return tsConformRunCases(r, f, s, conform.FrameCases(), seeds, func(seed int) conform.Case {
		rng := rand.New(rand.NewPCG(uint64(seed), 67))
		return conform.RandomFrame(fmt.Sprint("random_", seed), rng, conform.FrameRandomOps(false), n)
	})
}

func TestTypeScriptConformanceFrame(t *testing.T) {
	node := tooltest.RequireNode(t)
	lib := tsConformLib(t)
	seeds := 300
	if testing.Short() {
		seeds = 30
	}
	for _, controlled := range []bool{false, true} {
		t.Run(fmt.Sprint("controlled=", controlled), func(t *testing.T) {
			s := conform.Suite{Name: fmt.Sprint("typescript frame (controlled=", controlled, ")"), Ops: append(conform.FrameSuiteOps(false), budgetOps(controlled)...), Free: tsFrameFree(controlled)}
			runner := tsconformtest.Runner{Session: tsconformtest.Start(t, node, lib)}
			res := tsFrameRun(runner, tsconformtest.Frame(controlled), s, seeds, 150)
			if res.ran < seeds {
				t.Fatalf("only %d cases ran", res.ran)
			}
			tsReport(t, res)
		})
	}
}

// tsFrameFree are the operations of the frames that count no compute units: captures are no event.
func tsFrameFree(controlled bool) []string {
	if !controlled {
		return nil
	}
	return []string{"frame.open", "frame.undo", "frame.drop", "frame.save", "frame.restore"}
}

func budgetOps(controlled bool) []string {
	if controlled {
		return tsconformtest.ExecBudgetOps
	}
	return nil
}

// TestTypeScriptConformanceFrameDetectsMutants is the negative control of TestTypeScriptConformanceFrame
// for the library's own functions of the frame; frame.mark, frame.undo, frame.save and frame.restore are
// printed code, whose mutants are in TestTypeScriptConformanceFramePrintedDetectsMutants.
func TestTypeScriptConformanceFrameDetectsMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	node := tooltest.RequireNode(t)
	mutants := []tsMutant{
		{name: "a write does not go on the trail", sig: "setCapture(slot: number", old: "this.trail.push({ f: this.frame, slot, old: this.frame[slot]! });", new: ""},
		{name: "a write trails the new value", sig: "setCapture(slot: number", old: "old: this.frame[slot]!", new: "old: v"},
		{name: "a write is not made", sig: "setCapture(slot: number", old: "this.frame[slot] = v;", new: ""},
		{name: "a new frame has no empty slots", sig: "takeFrame(n: number", old: "f.fill(null);", new: "f.fill(emptyFrame as unknown as null);"},
		{name: "a frame of no slots is not shared", sig: "openFrame(n: number", old: "n === 0 && fresh !== true ? emptyFrame : this.takeFrame(n)", new: "this.takeFrame(n)"},
		{name: "a fresh frame is the shared one", sig: "openFrame(n: number", old: "n === 0 && fresh !== true ? emptyFrame : this.takeFrame(n)", new: "n === 0 ? emptyFrame : this.takeFrame(n)"},
		{name: "a new frame counts a unit for each of its slots", sig: "takeFrame(n: number", old: "f.fill(null);", new: "this.units += n;\n    f.fill(null);", charges: true},
		{name: "a rewind passes a current frame", sig: "rewindFrames(m: number)", old: "while (sizes.length > m) {", new: "while (sizes.length > Math.max(m - 1, 0)) {"},
		{name: "a rewind leaves the frames it gives back filled", sig: "rewindFrames(m: number)", old: "this.stackFrames[n]![i]!.fill(null);", new: ""},
		{name: "a frame is taken from another size", sig: "takeFrame(n: number)", old: "let fs = this.stackFrames[n];", new: "let fs = this.stackFrames[n === 1 ? 2 : n];"},
		{name: "a frame taken again is the top one", sig: "takeFrame(n: number)", old: "return fs[i]!;", new: "return fs[fs.length - 1]!;"},
	}
	for _, m := range mutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			lib := tsMutate(t, m)
			s := conform.Suite{Name: "typescript frame mutant", Ops: append(conform.FrameSuiteOps(false), budgetOps(m.charges)...), Free: tsFrameFree(m.charges)}
			runner := tsconformtest.Runner{Session: tsconformtest.Start(t, node, lib)}
			res := tsFrameRun(runner, tsconformtest.Frame(m.charges), s, 150, 150)
			for _, err := range res.fails {
				op, kind := tsFailureKind(err)
				if m.charges && kind != "bound" && kind != "exact" && kind != "free" {
					continue
				}
				t.Logf("detected at %s (%s):\n%v", op, kind, strings.SplitN(err.Error(), "\ncase:", 2)[0])
				return
			}
			t.Fatalf("the suite did not notice: %d cases ran, %d failed", res.ran, len(res.fails))
		})
	}
}

// TestTypeScriptConformanceFramePrintedDetectsMutants is the negative control of the code that the printer prints for the operations of the family:
// the suite runs that code, so a change of it must fail.
func TestTypeScriptConformanceFramePrintedDetectsMutants(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	mutants := []tsPrintedMutant{
		{name: "a mark leaves out the position", method: "op_frame_mark", old: "const r0Pos = this.pos;", new: "const r0Pos = 0;"},
		{name: "a mark leaves out the trail", method: "op_frame_mark", old: "const r0Trail = this.trail.length;", new: "const r0Trail = 0;"},
		{name: "an undo does not unwind the trail", method: "op_frame_undo", old: "u.f[u.slot] = u.old;", new: ""},
		{name: "an undo keeps the entries", method: "op_frame_undo", old: "truncate(this.trail, p0);", new: ""},
		{name: "an undo counts a unit for each write it undoes", method: "op_frame_undo", old: "u.f[u.slot] = u.old;", new: "this.units++;\n      u.f[u.slot] = u.old;", charges: true},
		{name: "a save keeps what was saved before", method: "op_frame_save", old: "truncate(this.saved, 0);", new: ""},
		{name: "a save counts a unit for each slot", method: "op_frame_save", old: "this.saved.push(x);", new: "this.units++;\n      this.saved.push(x);", charges: true},
		{name: "a restore reads the first slot only", method: "op_frame_restore", old: "p0[t] = this.saved[t]!;", new: "p0[t] = this.saved[0]!;"},
		{name: "a restore counts a unit for each slot", method: "op_frame_restore", old: "p0[t] = this.saved[t]!;", new: "this.units++;\n      p0[t] = this.saved[t]!;", charges: true},
	}
	tsDetectPrinted(t, mutants, func(r tsconformtest.Runner, charges bool) tsConformResult {
		s := conform.Suite{Name: "typescript frame printed mutant", Ops: append(conform.FrameSuiteOps(false), budgetOps(charges)...), Free: tsFrameFree(charges)}
		return tsFrameRun(r, tsconformtest.Frame(charges), s, 150, 150)
	})
}
