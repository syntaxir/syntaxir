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
		if _, ok := p.bodyOf(r)(p, 0); !ok || plain != 1 || deep != 0 {
			t.Errorf("at the threshold: ok %v, plain form ran %d times, resumable form %d times; want the plain form once", ok, plain, deep)
		}
		p.Depth = 8
		if _, ok := p.bodyOf(r)(p, 0); !ok || plain != 1 || deep != 1 {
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
		if _, ok := p.bodyOf(r)(p, 0); !ok || plain != 1 || deep != 0 {
			t.Errorf("at the threshold: ok %v, plain form ran %d times, resumable form %d times; want the plain form once", ok, plain, deep)
		}
		p.Depth = 8
		if _, ok := p.bodyOf(r)(p, 0); !ok || plain != 1 || deep != 1 {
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
			run := func(at int) (string, int) {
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
				return oprShow(UnboxNode(v)) + " " + map[bool]string{true: "ok", false: "fail"}[ok], operatorsFrameChunks(&p.deep.stacks)
			}
			below, belowBytes := run(1 << 20)
			past, pastBytes := run(2)
			if below != past {
				t.Fatalf("round %d input %q: %s below the threshold, %s past it", round, tr.in, below, past)
			}
			if belowBytes != 0 {
				t.Fatalf("round %d input %q: a parse below the threshold reached %d chunks of frame stacks", round, tr.in, belowBytes)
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

// TestDeepThresholdOfALevel checks that a level of an Operators Rule called at the threshold runs in the plain
// form and one called past it in the resumable form: the first level of a parse of a rule that matches
// nothing takes a frame of the resumable form of a level only past the threshold.
func TestDeepThresholdOfALevel(t *testing.T) {
	for _, c := range []struct {
		name string
		at   int
		want bool
	}{{"at the threshold", 3, false}, {"past the threshold", 2, true}} {
		r := &Rule{Name: "e", OperatorsRule: &OperatorsRule{}}
		p := &Parser{MaxDepth: 1 << 20}
		p.deep.begin()
		p.deep.at, p.Depth = c.at, 3
		if _, ok := p.OperatorsRuleParse(r, 0); ok {
			t.Fatalf("%s: a rule of no operands matched", c.name)
		}
		if got := len(p.deep.stacks.operatorsRuleLevel.chunks) > 0; got != c.want {
			t.Errorf("%s: the first level took a frame of the resumable form: %v, want %v", c.name, got, c.want)
		}
	}
}

// operatorsFrameChunks is the number of chunks of the frame stacks of the resumable forms of an
// Operators Rule in s, which a parser that started with none has taken a frame from.
func operatorsFrameChunks(s *deepStacks) int {
	return len(s.OperatorsRuleParse.chunks) + len(s.operatorsRuleLevel.chunks) + len(s.operatorsRuleExpr.chunks) +
		len(s.operatorsRuleNud.chunks) + len(s.longest.chunks) + len(s.skipTrivia.chunks)
}

// TestDeepFramesCounted checks that the memory of a parse counts its call stack by the deepest nesting,
// the level bytes of its grammar for each level, and not by the frames that its levels take from the
// frame stacks, so that the count does not depend on the threshold: a frame taken adds nothing, a
// nesting deeper than any before adds a level, and a nesting that goes back and comes again no deeper
// adds nothing.
func TestDeepFramesCounted(t *testing.T) {
	type frame struct{ a [4]int }
	var owner DeepOwner
	g := NewGrammar(100)
	g.SetLevel(1000)
	p := &Parser{MaxDepth: 100}
	p.setGrammar(g)
	p.deep.begin()
	before := p.heldBytes()
	DeepTake[frame](p, &owner, 0)
	if got := p.heldBytes() - before; got != 0 {
		t.Errorf("a frame taken adds %d bytes to the parse's memory, want none", got)
	}
	DeepGive[frame](p, 0)
	p.Enter()
	p.Enter()
	if got := p.heldBytes() - before; got != 2000 {
		t.Errorf("a new level adds %d bytes over two levels, want 2000", got)
	}
	p.Depth--
	p.Enter()
	if got := p.heldBytes() - before; got != 2000 {
		t.Errorf("a level no deeper than the deepest makes the count %d, want 2000", got)
	}
}

// TestDepthStopIsNoEvaluation checks that a call that the nesting limit stops is not an evaluation of
// the rule's body, in the plain and the resumable form of invoke and of the plain invocation, in the
// Node and the typed library: the limit stops the call before rule.body, which counts the evaluation, as
// the compositions of invoke order it. A call that reaches the limit and no more runs its body.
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
	reached := func(t *testing.T, name string, ran *int, call func()) {
		t.Helper()
		x := func() (x any) {
			defer func() { x = recover() }()
			call()
			return nil
		}()
		if x != nil || *ran != 1 {
			t.Errorf("%s: a call that reaches the nesting limit stopped with %v and ran its body %d times, want once", name, x, *ran)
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
		// A call that reaches the limit, and no more, runs its body.
		ran = 0
		r = &Rule{Rec: true, Body: func(*Parser, int) (*valueimpl.Node, bool) { ran++; return nil, false }}
		p = &Parser{MaxDepth: 5}
		p.deep.begin()
		p.deep.at, p.Depth = c.at, 4
		reached(t, "node "+c.name, &ran, func() { c.call(p, r) })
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
		ran = 0
		r = &TRule{Rule: &Rule{Rec: true}, Body: func(*TParser, int) (any, bool) { ran++; return nil, false }}
		p = &TParser{Parser: &Parser{MaxDepth: 5}}
		p.deep.begin()
		p.deep.at, p.Depth = c.at, 4
		reached(t, "typed "+c.name, &ran, func() { c.call(p, r) })
	}
}

// TestBodyAtTheCallSite checks the printed call sites of rule.body, through invoke and the plain
// invocation, in the Node and the typed library: a rule entered at the threshold runs its plain form
// and one entered past it its resumable form, the deepest nesting is the depth of the deepest call, and a
// call within the threshold that an observation tracks counts its evaluation while an untracked one runs
// the body in place.
func TestBodyAtTheCallSite(t *testing.T) {
	node := []struct {
		name string
		call func(p *Parser, r *Rule)
	}{
		{"invoke", func(p *Parser, r *Rule) { p.invoke(r, 0) }},
		{"plain invocation", func(p *Parser, r *Rule) { p.invokePlainBody(r, 0) }},
	}
	for _, c := range node {
		var plain, deep int
		r := &Rule{Rec: true,
			Body: func(*Parser, int) (*valueimpl.Node, bool) { plain++; return nil, true },
			Deep: func(*Parser, int) Frame[*Parser] {
				return &formSpy[*Parser]{ran: &deep, set: func(p *Parser) { p.DeepV, p.DeepOK = nil, true }}
			},
		}
		p := &Parser{MaxDepth: 1 << 20}
		p.deep.begin()
		p.deep.at, p.Depth = 7, 6
		c.call(p, r)
		if plain != 1 || deep != 0 || p.depthPeak != 7 {
			t.Errorf("node %s entered at the threshold: plain form %d, resumable form %d, deepest nesting %d; want the plain form once at 7", c.name, plain, deep, p.depthPeak)
		}
		p.Depth = 7
		c.call(p, r)
		if plain != 1 || deep != 1 || p.depthPeak != 8 {
			t.Errorf("node %s entered past the threshold: plain form %d, resumable form %d, deepest nesting %d; want the resumable form once at 8", c.name, plain, deep, p.depthPeak)
		}
		if p.bodyRule != nil {
			t.Errorf("node %s: bodyRule holds a rule after the call", c.name)
		}
		// Within the threshold, an observed parse counts the evaluation of the body, and an
		// untracked one does not reach the observation.
		for _, tracked := range []bool{true, false} {
			plain = 0
			o := &observation{stack: make([]observationCall, 1)}
			p := &Parser{MaxDepth: 1 << 20}
			p.deep.begin()
			if tracked {
				p.Observation = o
				p.setTracking()
			}
			c.call(p, r)
			if want := map[bool]int{true: 1, false: 0}[tracked]; plain != 1 || o.stack[0].event.Evals != want {
				t.Errorf("node %s, tracked %v: the body ran %d times and the observation counted %d evaluations, want once and %d", c.name, tracked, plain, o.stack[0].event.Evals, want)
			}
		}
	}
	typed := []struct {
		name string
		call func(p *TParser, r *TRule)
	}{
		{"invoke", func(p *TParser, r *TRule) { p.invoke(r, 0) }},
		{"plain invocation", func(p *TParser, r *TRule) { p.invokePlainBody(r, 0) }},
	}
	for _, c := range typed {
		var plain, deep int
		r := &TRule{Rule: &Rule{Rec: true},
			Body: func(*TParser, int) (any, bool) { plain++; return nil, true },
			Deep: func(*TParser, int) Frame[*TParser] {
				return &formSpy[*TParser]{ran: &deep, set: func(p *TParser) { p.DeepTV, p.DeepOK = nil, true }}
			},
		}
		p := &TParser{Parser: &Parser{MaxDepth: 1 << 20}}
		p.deep.begin()
		p.deep.at, p.Depth = 7, 6
		c.call(p, r)
		if plain != 1 || deep != 0 || p.depthPeak != 7 {
			t.Errorf("typed %s entered at the threshold: plain form %d, resumable form %d, deepest nesting %d; want the plain form once at 7", c.name, plain, deep, p.depthPeak)
		}
		p.Depth = 7
		c.call(p, r)
		if plain != 1 || deep != 1 || p.depthPeak != 8 {
			t.Errorf("typed %s entered past the threshold: plain form %d, resumable form %d, deepest nesting %d; want the resumable form once at 8", c.name, plain, deep, p.depthPeak)
		}
		if p.bodyRule != nil {
			t.Errorf("typed %s: bodyRule holds a rule after the call", c.name)
		}
		for _, tracked := range []bool{true, false} {
			plain = 0
			o := &observation{stack: make([]observationCall, 1)}
			p := &TParser{Parser: &Parser{MaxDepth: 1 << 20}}
			p.deep.begin()
			if tracked {
				p.Observation = o
				p.setTracking()
			}
			c.call(p, r)
			if want := map[bool]int{true: 1, false: 0}[tracked]; plain != 1 || o.stack[0].event.Evals != want {
				t.Errorf("typed %s, tracked %v: the body ran %d times and the observation counted %d evaluations, want once and %d", c.name, tracked, plain, o.stack[0].event.Evals, want)
			}
		}
	}
}
