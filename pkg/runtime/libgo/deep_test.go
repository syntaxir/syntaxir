package libgo

import (
	"fmt"
	"strings"
	"testing"
)

// deepToy is the parser of the driver tests: a log, a driver, and the stack of the one frame type.
type deepToy struct {
	log    strings.Builder
	d      deepDriver[*deepToy]
	frames frameStack[toyFrame]
	ret    int
	// panicAt makes the frame of that n panic when it first runs.
	panicAt int
	// nested starts a driver of its own for the frame of that n, as a host call that reaches a
	// cycle past the threshold does.
	nested int
	// recoverNested makes the host call of the frame of nested recover a panic of its driver and go on
	// with a sum of 0, as a host call that catches a failure of the parse it runs would.
	recoverNested bool
}

// toyFrame sums n, n-1, ..., 1 by recursion: each frame calls the one for n-1, and protects its body
// with a cleanup that logs n.
type toyFrame struct {
	pc        int32
	protected bool
	n         int
	keep      *int // a pointer, which give must clear
}

func (p *deepToy) pushToy(n int) {
	f := p.frames.take()
	f.n = n
	x := n
	f.keep = &x
	p.d.push(f)
}

func (f *toyFrame) Step(p *deepToy) bool {
	switch f.pc {
	case 1:
		f.n += p.ret
		p.ret = f.n
		f.protected = false
		fmt.Fprintf(&p.log, "end %d\n", f.n)
		return true
	}
	f.protected = true
	if f.n == p.panicAt {
		panic(fmt.Sprintf("stop at %d", f.n))
	}
	if f.n == 0 {
		p.ret = 0
		f.protected = false
		return true
	}
	f.pc = 1
	if f.n == p.nested {
		// A host call that runs a driver of its own and then resumes this frame.
		g := p.frames.take()
		g.n = f.n - 1
		if p.recoverNested {
			func() {
				defer func() {
					if x := recover(); x != nil {
						fmt.Fprintf(&p.log, "recovered %v\n", x)
						p.ret = 0
					}
				}()
				p.d.drive(p, g)
			}()
		} else {
			p.d.drive(p, g)
		}
		return f.Step(p)
	}
	p.pushToy(f.n - 1)
	return false
}

func (f *toyFrame) Cleanup(p *deepToy) {
	if f.protected {
		f.protected = false
		fmt.Fprintf(&p.log, "cleanup %d\n", f.n)
	}
}

func (f *toyFrame) Release(p *deepToy) { p.frames.give() }

func TestDeepDriverRuns(t *testing.T) {
	p := &deepToy{panicAt: -1, nested: -1}
	f := p.frames.take()
	f.n = 100
	p.d.drive(p, f)
	if p.ret != 5050 {
		t.Errorf("sum %d, want 5050", p.ret)
	}
	if p.frames.n != 0 || len(p.d.frames) != 0 {
		t.Errorf("%d frames taken and %d on the driver after the run", p.frames.n, len(p.d.frames))
	}
	// Every frame given back is cleared, so the stack keeps no pointer alive.
	for _, c := range p.frames.chunks {
		for i := range c {
			if c[i] != (toyFrame{}) {
				t.Fatalf("frame %d not cleared: %+v", i, c[i])
			}
		}
	}
	if len(p.frames.chunks) != 4 {
		t.Errorf("the frame stack has %d chunks, want 4 for 101 frames", len(p.frames.chunks))
	}
	p.frames.begin()
	if p.frames.n != 0 {
		t.Errorf("a new parse starts with %d frames taken", p.frames.n)
	}
}

// TestDeepDriverUnwinds checks that a panic runs the pending cleanups from the top down, gives the
// frames back and keeps its value, and that a nested driver unwinds only its own frames.
func TestDeepDriverUnwinds(t *testing.T) {
	for _, nested := range []int{-1, 5} {
		p := &deepToy{panicAt: 2, nested: nested}
		f := p.frames.take()
		f.n = 8
		got := func() (x any) {
			defer func() { x = recover() }()
			p.d.drive(p, f)
			return nil
		}()
		if got != "stop at 2" {
			t.Errorf("nested %d: panic %v, want its own value", nested, got)
		}
		var want strings.Builder
		for n := 2; n <= 8; n++ {
			fmt.Fprintf(&want, "cleanup %d\n", n)
		}
		if p.log.String() != want.String() {
			t.Errorf("nested %d: log\n%s\nwant\n%s", nested, p.log.String(), want.String())
		}
		if p.frames.n != 0 || len(p.d.frames) != 0 {
			t.Errorf("nested %d: %d frames taken and %d on the driver after the panic", nested, p.frames.n, len(p.d.frames))
		}
	}
}

// TestDeepDriverNestedRecovers checks that a nested driver whose panic its host call recovers unwinds only
// its own frames: the outer driver goes on with its frames as they were and ends them.
func TestDeepDriverNestedRecovers(t *testing.T) {
	p := &deepToy{panicAt: 2, nested: 5, recoverNested: true}
	f := p.frames.take()
	f.n = 8
	p.d.drive(p, f)
	const want = "cleanup 2\ncleanup 3\ncleanup 4\nrecovered stop at 2\nend 5\nend 11\nend 18\nend 26\n"
	if p.log.String() != want {
		t.Errorf("log\n%s\nwant\n%s", p.log.String(), want)
	}
	if p.ret != 26 {
		t.Errorf("sum %d, want 26", p.ret)
	}
	if p.frames.n != 0 || len(p.d.frames) != 0 {
		t.Errorf("%d frames taken and %d on the driver after the run", p.frames.n, len(p.d.frames))
	}
}

// TestDeepStacksFollowTheirPackage runs the frame stacks of two generated packages in turn on one
// parser, as the parser pool does for every package that imports the library: the packages give
// different frame types the same index, so a parse for one package must not take a frame from a stack
// that a parse for the other left, and finds the stacks of its own package again after it.
func TestDeepStacksFollowTheirPackage(t *testing.T) {
	type frameA struct{ a int }
	type frameB struct{ b string }
	var ownerA, ownerB DeepOwner
	p := &Parser{}
	for round := range 3 {
		p.deep.begin()
		a := DeepTake[frameA](p, &ownerA, 0)
		a.a = round + 1
		DeepGive[frameA](p, 0)
		b := keepBudgetFor(p)
		p.deep = p.deep.keep(&b)

		p.deep.begin()
		x := DeepTake[frameB](p, &ownerB, 0)
		if x.b != "" {
			t.Fatalf("round %d: package B took a frame that is not cleared: %+v", round, *x)
		}
		x.b = "b"
		DeepGive[frameB](p, 0)
		b = keepBudgetFor(p)
		p.deep = p.deep.keep(&b)
	}
}

// keepBudgetFor returns the budget with which the release of p keeps its scratch.
func keepBudgetFor(*Parser) keepBudget { return newKeepBudget() }
