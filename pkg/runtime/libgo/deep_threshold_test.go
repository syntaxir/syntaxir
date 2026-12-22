package libgo

import (
	"errors"
	"math/rand"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// formSpy is the resumable form of the bodies of TestDeepThreshold: it records that it ran and returns
// the result at once.
type formSpy[P any] struct {
	ran *int
	set func(P)
}

func (f *formSpy[P]) Step(p P) bool {
	*f.ran++
	f.set(p)
	return true
}

func (f *formSpy[P]) Release(P) {}

// TestDeepThreshold checks that the body of a rule with a resumable form runs in that form exactly
// when the nesting is past the threshold, in the Node and the typed library, and that a level of an
// Operators Rule takes a frame of its resumable form exactly then too: below the threshold no frame
// stack is reached, and the parse counts none of their memory.
func TestDeepThreshold(t *testing.T) {
	t.Run("node body", func(t *testing.T) {
		var plain, deep int
		r := &Rule{
			Body: func(*Parser, int) (*valueimpl.Node, bool) { plain++; return nil, true },
			Deep: func(*Parser, int) Frame[*Parser] {
				return &formSpy[*Parser]{ran: &deep, set: func(p *Parser) { p.DeepV, p.DeepOK = nil, true }}
			},
		}
		p := &Parser{}
		p.deep.begin()
		p.deep.at, p.Depth = 7, 7
		if _, ok := p.body(r, 0); !ok || plain != 1 || deep != 0 {
			t.Errorf("at the threshold: ok %v, plain form ran %d times, resumable form %d times; want the plain form once", ok, plain, deep)
		}
		p.Depth = 8
		if _, ok := p.body(r, 0); !ok || plain != 1 || deep != 1 {
			t.Errorf("past the threshold: ok %v, plain form ran %d times, resumable form %d times; want the resumable form once", ok, plain, deep)
		}
	})
	t.Run("typed body", func(t *testing.T) {
		var plain, deep int
		r := &TRule{
			Rule: &Rule{},
			Body: func(*TParser, int) (any, bool) { plain++; return nil, true },
			Deep: func(*TParser, int) Frame[*TParser] {
				return &formSpy[*TParser]{ran: &deep, set: func(p *TParser) { p.DeepTV, p.DeepOK = nil, true }}
			},
		}
		p := &TParser{Parser: &Parser{}}
		p.deep.begin()
		p.deep.at, p.Depth = 7, 7
		if _, ok := p.body(r, 0); !ok || plain != 1 || deep != 0 {
			t.Errorf("at the threshold: ok %v, plain form ran %d times, resumable form %d times; want the plain form once", ok, plain, deep)
		}
		p.Depth = 8
		if _, ok := p.body(r, 0); !ok || plain != 1 || deep != 1 {
			t.Errorf("past the threshold: ok %v, plain form ran %d times, resumable form %d times; want the resumable form once", ok, plain, deep)
		}
	})
	t.Run("operators rule level", func(t *testing.T) {
		rng := rand.New(rand.NewSource(1))
		reached := 0
		for round := range 300 {
			tr := &oprTrace{}
			for range 3 {
				tr.envs = append(tr.envs, &Env{})
				tr.errs = append(tr.errs, &sxirvalue.SyntaxError{Pos: len(tr.errs)})
				tr.nodes = append(tr.nodes, nodeOfData(&Data{}))
			}
			r := oprRule(rng, tr)
			tr.in = "-a+b*!a"[:1+rng.Intn(7)]
			run := func(at int) (string, uint64) {
				tr.log = nil
				p := &Parser{MaxDepth: 1 << 20}
				p.deep.begin()
				p.deep.at, p.Depth = at, 3
				v, ok := func() (v *valueimpl.Node, ok bool) {
					defer func() {
						if x := recover(); x != nil {
							if _, isFatal := x.(fatal); !isFatal {
								panic(x)
							}
						}
					}()
					return p.OperatorsRuleParse(r, 0)
				}()
				return oprShow(UnboxNode(v)) + " " + map[bool]string{true: "ok", false: "fail"}[ok], p.deep.bytes()
			}
			below, belowBytes := run(1 << 20)
			past, pastBytes := run(2)
			if below != past {
				t.Fatalf("round %d input %q: %s below the threshold, %s past it", round, tr.in, below, past)
			}
			if belowBytes != 0 {
				t.Fatalf("round %d input %q: a parse below the threshold reached %d bytes of frame stacks", round, tr.in, belowBytes)
			}
			if pastBytes > 0 {
				reached++
			}
		}
		if reached == 0 {
			t.Error("no parse past the threshold took a frame of the resumable form of a level")
		}
	})
}

// TestDeepFramesCounted checks that the memory of a parse counts the frame stacks that it reached: the
// chunks of the stacks of the generated package's frames as well as those of the library's.
func TestDeepFramesCounted(t *testing.T) {
	type frame struct{ a [4]int }
	var owner DeepOwner
	p := &Parser{}
	p.deep.begin()
	before := p.heldBytes()
	DeepTake[frame](p, &owner, 0)
	got := p.heldBytes() - before
	if want := p.deep.bytes(); want == 0 || got != want {
		t.Errorf("a frame taken adds %d bytes to the parse's memory; its stacks count %d", got, want)
	}
	DeepGive[frame](p, 0)
}

// TestDepthStopIsNoEvaluation checks that a call that the nesting limit stops is not an evaluation of
// the rule's body, in the plain and the resumable form of invoke and of the plain invocation, in the
// Node and the typed library: the limit stops the call before rule.body, which counts the evaluation, as
// the compositions of invoke order it.
func TestDepthStopIsNoEvaluation(t *testing.T) {
	stopped := func(t *testing.T, name string, o *observation, ran *int, call func()) {
		t.Helper()
		x := func() (x any) {
			defer func() { x = recover() }()
			call()
			return nil
		}()
		f, ok := x.(fatal)
		var le *sxirruntime.LimitError
		if !ok || !errors.As(f.err, &le) || le.Kind != sxirruntime.LimitDepth {
			t.Errorf("%s: stopped with %v, want a LimitError of kind LimitDepth", name, x)
			return
		}
		if *ran != 0 || o.stack[0].event.Evals != 0 {
			t.Errorf("%s: the body ran %d times and the call counts %d evaluations, want none", name, *ran, o.stack[0].event.Evals)
		}
	}
	for _, c := range []struct {
		name string
		at   int
		call func(p *Parser, r *Rule)
	}{
		{"invoke", 1 << 20, func(p *Parser, r *Rule) { p.invoke(r, 0) }},
		{"plain invocation", 1 << 20, func(p *Parser, r *Rule) { p.invokePlainBody(r, 0) }},
		{"resumable invoke", 0, func(p *Parser, r *Rule) { p.deep.driver.drive(p, p.deepTakeInvoke(r, 0)) }},
		{"resumable plain invocation", 0, func(p *Parser, r *Rule) { p.deep.driver.drive(p, p.deepTakeInvokePlainBody(r, 0)) }},
	} {
		ran := 0
		r := &Rule{Rec: true, Body: func(*Parser, int) (*valueimpl.Node, bool) { ran++; return nil, true }}
		p := &Parser{MaxDepth: 5}
		p.deep.begin()
		o := &observation{stack: make([]observationCall, 1)}
		p.Observation, p.deep.at, p.Depth = o, c.at, 5
		stopped(t, "node "+c.name, o, &ran, func() { c.call(p, r) })
	}
	for _, c := range []struct {
		name string
		at   int
		call func(p *TParser, r *TRule)
	}{
		{"invoke", 1 << 20, func(p *TParser, r *TRule) { p.invoke(r, 0) }},
		{"plain invocation", 1 << 20, func(p *TParser, r *TRule) { p.invokePlainBody(r, 0) }},
		{"resumable invoke", 0, func(p *TParser, r *TRule) { p.deep.tdriver.drive(p, p.deepTakeInvoke(r, 0)) }},
		{"resumable plain invocation", 0, func(p *TParser, r *TRule) { p.deep.tdriver.drive(p, p.deepTakeInvokePlainBody(r, 0)) }},
	} {
		ran := 0
		r := &TRule{Rule: &Rule{Rec: true}, Body: func(*TParser, int) (any, bool) { ran++; return nil, true }}
		p := &TParser{Parser: &Parser{MaxDepth: 5}}
		p.deep.begin()
		o := &observation{stack: make([]observationCall, 1)}
		p.Observation, p.deep.at, p.Depth = o, c.at, 5
		stopped(t, "typed "+c.name, o, &ran, func() { c.call(p, r) })
	}
}
