package vm

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
)

// chainFrame is a test frame that pushes a chain of depth more frames, and, at the bottom of the
// chain, makes a host call (run) that runs a nested run on the same stack. Each frame checks that it
// is the top of the stack whenever it runs, and counts its return in *done.
type chainFrame struct {
	t      *testing.T
	depth  int
	called bool
	run    func()
	done   *int
}

func (f *chainFrame) next(mc *ivmMachine, vm *Program, res iresult) (iframe, iresult, bool) {
	if top := mc.stack[len(mc.stack)-1]; top != iframe(f) {
		f.t.Fatal("a frame runs while it is not the top of the stack")
	}
	if f.depth > 0 && !f.called {
		f.called = true
		return &chainFrame{t: f.t, depth: f.depth - 1, run: f.run, done: f.done}, iresult{}, false
	}
	if f.depth > 0 && !res.ok {
		f.t.Fatal("a frame resumed without the result of its call")
	}
	if f.depth == 0 && f.run != nil {
		f.run()
	}
	*f.done++
	return nil, iresult{ok: true}, true
}

func TestNestedRunsShareTheStack(t *testing.T) {
	p := &state.Parser{}
	im := ivmMachineOf(p)
	if ivmMachineOf(p) != im || im.Machine != machineOf(p) {
		t.Fatal("the iterative state is not shared by reference with the parser's VM state")
	}
	// The nested run pushes many more frames than the stack holds when it starts, so that it moves
	// the stack under the outer run.
	const outer, nested = 4, 1000
	var done int
	run := func() {
		base := len(im.stack)
		if res := im.iterate(nil, &chainFrame{t: t, depth: nested, done: &done}); !res.ok {
			t.Fatal("the nested run failed")
		}
		if len(im.stack) != base {
			t.Fatalf("a nested run left the stack at %d, want its base %d", len(im.stack), base)
		}
	}
	if res := im.iterate(nil, &chainFrame{t: t, depth: outer, run: run, done: &done}); !res.ok {
		t.Fatal("the outer run failed")
	}
	if want := outer + 1 + nested + 1; done != want {
		t.Fatalf("%d frames returned, want %d", done, want)
	}
	if len(im.stack) != 0 {
		t.Fatalf("the stack holds %d frames after the outer run", len(im.stack))
	}
}

// TestResetDropsTheStack checks that a release lets go of the storage of the stack: a pop leaves
// its frame beyond the stack's length, so storage kept from parse to parse would hold the frames,
// and the memory, of the deepest point of a parse that a Document does not count.
func TestResetDropsTheStack(t *testing.T) {
	t.Run("popped", func(t *testing.T) {
		p := &state.Parser{}
		im := ivmMachineOf(p)
		const depth = 100
		var done int
		if res := im.iterate(nil, &chainFrame{t: t, depth: depth, done: &done}); !res.ok {
			t.Fatal("the run failed")
		}
		if len(im.stack) != 0 || cap(im.stack) <= depth {
			t.Fatalf("after the run the stack has length %d and capacity %d, want 0 and more than %d", len(im.stack), cap(im.stack), depth)
		}
		if f := im.stack[:1][0]; f == nil {
			t.Fatal("the popped frame is not in the storage; the test checks nothing")
		}
		machineOf(p).Release()
		if im.stack != nil || machineOf(p).StackCap() != 0 {
			t.Fatalf("the released stack has capacity %d", cap(im.stack))
		}
	})
	t.Run("panicked", func(t *testing.T) {
		p := &state.Parser{}
		im := ivmMachineOf(p)
		// A parse that ended with a panic leaves its frames on the stack.
		im.stack = append(im.stack, &chainFrame{}, &chainFrame{})
		machineOf(p).Keep(0, true)
		if im.stack != nil || cap(im.stack) != 0 {
			t.Fatalf("the kept stack has length %d and capacity %d", len(im.stack), cap(im.stack))
		}
	})
}

// TestRunnerOfAMachineBesideTheParser checks that a machine that is not the parser's backend state,
// such as the state of a handoff to the VM, gets an iterative state of its own: the same one on each
// call, over that machine, and not the one of the parser's VM state.
func TestRunnerOfAMachineBesideTheParser(t *testing.T) {
	p := &state.Parser{}
	own := ivmMachineOf(p)
	mc := &Machine{p: p}
	im := mc.runner()
	if im.Machine != mc || mc.runner() != im {
		t.Fatal("the iterative state of a machine is not kept over that machine")
	}
	if im == own || ivmMachineOf(p) != own || machineOf(p) == mc {
		t.Fatal("a machine beside the parser shares the iterative state of the parser's VM state")
	}
	var done int
	if res := im.iterate(nil, &chainFrame{t: t, depth: 3, done: &done}); !res.ok || done != 4 {
		t.Fatalf("a run on the machine beside the parser: ok %v, %d returns, want 4", res.ok, done)
	}
	if len(own.stack) != 0 {
		t.Fatalf("a run on the machine beside the parser left %d frames on the parser's stack", len(own.stack))
	}
}
