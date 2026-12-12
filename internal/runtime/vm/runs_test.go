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

func TestResetClearsTheStack(t *testing.T) {
	p := &state.Parser{}
	im := ivmMachineOf(p)
	// A parse that ended with a panic leaves its frames on the stack.
	im.stack = append(im.stack, &chainFrame{}, &chainFrame{})
	held := im.stack[:2]
	machineOf(p).Release()
	if len(im.stack) != 0 {
		t.Fatalf("the stack holds %d frames after a release", len(im.stack))
	}
	for i, f := range held {
		if f != nil {
			t.Fatalf("slot %d of the released stack still points to a frame", i)
		}
	}
}
