package libgo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/internal/testing/valuetest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

func documentTestRules() (*Rule, *Rule) {
	item := &Rule{Id: 1, Name: "item", Memo: true, DocMemo: true, Seen: -1}
	item.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		return p.MatchLiteral([]rune("a"), "a", IdAny, true)
	}
	main := &Rule{Id: 0, Name: "main", Memo: true, DocMemo: true, Seen: -1}
	main.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		start := p.Pos
		var children []*valueimpl.Node
		for {
			v, ok := p.Call(item, 0)
			if !ok {
				break
			}
			children = append(children, v)
		}
		if !p.AtEnd() {
			return nil, false
		}
		return p.buildNode(valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), 0).WithElems(children)), true
	}
	return main, item
}

func TestPrivateDocumentPrefixReuseAndFreshResult(t *testing.T) {
	main, _ := documentTestRules()
	for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
		d := testDocumentState(main, "aa", unit)
		o := parseOptions{unit: unit, maxDepth: defaultMaxDepth}
		first, err := d.parse(o)
		if err != nil || first == nil || D(first).Len() != 2 {
			t.Fatalf("unit %d: first parse = %v, %v", unit, first, err)
		}
		if err := d.edit(2, 2, "a"); err != nil {
			t.Fatal(err)
		}
		second, err := d.parse(o)
		if err != nil || second == nil || D(second).Len() != 3 || d.stats.Reused < 1 {
			t.Fatalf("unit %d: edited parse = %v, %v; stats = %+v", unit, second, err, d.stats)
		}
		if valuetest.At(D(first).Elem(0)) != valuetest.At(D(second).Elem(0)) {
			t.Fatalf("unit %d: safe prefix memo was not reused", unit)
		}
		if err := d.edit(0, 1, "b"); err != nil {
			t.Fatal(err)
		}
		if _, err := d.parse(o); err == nil {
			t.Fatalf("unit %d: changed prefix unexpectedly parsed", unit)
		}
	}
}

// TestPrivateDocumentExaminedSuffixAndEOF checks that an entry whose evaluation examined the slot
// after its end is dropped by an edit of that slot, after which the slot is the end of the text
// ("Reuse Model" in spec/runtime/documents.md: the examined range covers every slot examined).
func TestPrivateDocumentExaminedSuffixAndEOF(t *testing.T) {
	item := &Rule{Id: 1, Name: "item", Memo: true, DocMemo: true, Seen: -1}
	item.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		start := p.Pos
		v, ok := p.MatchLiteral([]rune("a"), "a", IdAny, true)
		if !ok {
			return nil, false
		}
		_, _, ok = p.Peek() // lookahead that extends beyond the consumed text
		p.Pos = start + 1
		return v, ok
	}
	main := &Rule{Id: 0, Name: "main", Memo: true, DocMemo: true, Seen: -1}
	main.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) { return p.Call(item, 0) }
	d := testDocumentState(main, "ab", sxirinput.CodePoints)
	o := parseOptions{maxDepth: defaultMaxDepth}
	if _, err := d.parse(o); err == nil { // suffix remains after the rule
		t.Fatal("expected whole-input failure")
	}
	if e := d.memo.get(0, &memoKey{rule: int32(item.Id)}, d.gen()); !e.found() || e.examined() <= 1 {
		t.Fatalf("lookahead dependency was not recorded: %+v", e)
	}
	if err := d.edit(1, 2, ""); err != nil {
		t.Fatal(err)
	}
	if e := liveEntry(d, item.Id, 0); e.found() {
		t.Fatal("lookahead-dependent memo survived edit")
	}
	if _, err := d.parse(o); err == nil {
		t.Fatal("EOF made the lookahead fail; parse must not reuse the old result")
	}
}

// liveEntry returns the node entry of rule at pos that a lookup of the next parse would find: an
// edit leaves an entry in its slot, and the lookup applies the edits it does not account for yet.
func liveEntry(d *documentState, rule, pos int) memoHit[*valueimpl.Node] {
	e := d.memo.get(pos, &memoKey{rule: int32(rule)}, d.gen())
	if !e.found() || !advanceEntry(e, pos, d.edits) {
		return memoHit[*valueimpl.Node]{}
	}
	return e
}

// gen returns the number of edits that the entries of the Document's memo account for at most.
func (d *documentState) gen() uint32 { return uint32(len(d.edits)) }

// movedEntry returns an entry of a table of its own at position 0 that holds v, which edits moved by
// shift since it was placed.
func movedEntry(v *valueimpl.Node, shift int32) memoHit[*valueimpl.Node] {
	d := draftAt(0, v, true, 1, false)
	d.examine(false, 1)
	e := storeDraft(new(memoTable[*valueimpl.Node]), d, memoKey{}, 0, 0)
	e.advance(0, shift)
	return e
}

func TestPrivateDocumentEditBoundariesAndUnit(t *testing.T) {
	main, _ := documentTestRules()
	d := testDocumentState(main, "é", sxirinput.Bytes)
	if err := d.edit(1, 1, "x"); err == nil || d.currentText() != "é" {
		t.Fatalf("interior UTF-8 edit = %v, text = %q", err, d.currentText())
	}
	if err := d.edit(0, 0, "\xff"); err != nil || !strings.HasPrefix(d.currentText(), "\xff") {
		t.Fatalf("invalid byte insertion = %v, text = %q", err, d.currentText())
	}
	if _, err := d.parse(parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}); err == nil || !strings.Contains(err.Error(), "unit") {
		t.Fatalf("unit change = %v", err)
	}
	if err := d.edit(-1, 0, "x"); err == nil {
		t.Fatal("invalid range was accepted")
	}
}

func TestPrivateDocumentInterruptionDiscardsMemo(t *testing.T) {
	main, _ := documentTestRules()
	d := testDocumentState(main, "aa", sxirinput.CodePoints)
	o := parseOptions{maxDepth: defaultMaxDepth}
	if _, err := d.parse(o); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := d.parse(parseOptions{maxDepth: defaultMaxDepth, context: ctx}); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-execution interruption = %v", err)
	}
	if d.memo.empty() {
		t.Fatal("pre-execution interruption discarded complete memo")
	}
	if err := d.edit(2, 2, "a"); err != nil {
		t.Fatal(err)
	}
	main.Body = func(*Parser, int) (*valueimpl.Node, bool) { panic(fatal{err: sxirruntime.ErrLimit}) }
	if _, err := d.parse(o); !errors.Is(err, sxirruntime.ErrLimit) {
		t.Fatalf("interruption = %v", err)
	}
	if !d.memo.empty() {
		t.Fatalf("execution interruption retained the memo")
	}
}

func TestDocumentReturnedRecoveryErrorOwnership(t *testing.T) {
	r := &Rule{Id: 0, Name: "main", Memo: true, DocMemo: true, Seen: -1}
	r.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		p.Pos = 1
		p.PushRecovered(&sxirvalue.SyntaxError{Line: 1, Col: 1, Expected: []string{"original"}, Messages: []string{"original"}})
		return p.buildNode(valueimpl.NewData(valueimpl.ErrorKind, 0, 1, 0)), true
	}
	d := testDocumentState(r, "x", sxirinput.CodePoints)
	o := parseOptions{maxDepth: defaultMaxDepth}
	_, first := d.parse(o)
	e, ok := first.(sxirvalue.SyntaxErrors)
	if !ok || len(e) != 1 {
		t.Fatal(first)
	}
	e[0].Messages[0] = "mutated"
	e[0].Expected[0] = "mutated"
	_, second := d.parse(o)
	next, ok := second.(sxirvalue.SyntaxErrors)
	if !ok || len(next) != 1 {
		t.Fatal(second)
	}
	if next[0].Messages[0] != "original" || next[0].Expected[0] != "original" {
		t.Fatalf("caller mutation changed cached diagnostics: %+v", next[0])
	}
}

// The copy that publishes the diagnostics of a reused result is Document work, which no Compute
// limit counts: a limit too small for the copy does not interrupt it, and the memo stays. The
// cancellation of the copy is TestDocumentDiagnosticPublicationCancellation.
func TestDocumentDiagnosticPublicationBudget(t *testing.T) {
	calls := 0
	r := &Rule{Id: 0, Name: "main", Memo: true, DocMemo: true, Seen: -1}
	r.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		calls++
		p.Pos = 1
		expected := make([]string, 2048)
		for i := range expected {
			expected[i] = "original"
		}
		p.PushRecovered(&sxirvalue.SyntaxError{Line: 1, Col: 1, Expected: expected, Messages: []string{"original"}})
		return p.buildNode(valueimpl.NewData(valueimpl.ErrorKind, 0, 1, 0)), true
	}
	d := testDocumentState(r, "x", sxirinput.CodePoints)
	normal := parseOptions{maxDepth: defaultMaxDepth, controls: true}
	if _, err := d.parse(normal); err == nil {
		t.Fatal("missing recovered diagnostic")
	}
	if calls != 1 {
		t.Fatalf("initial evaluations: %d", calls)
	}
	limited := normal
	limited.limits = sxirruntime.Limits{Compute: 64}
	if _, err := d.parse(limited); err == nil || errors.Is(err, sxirruntime.ErrLimit) {
		t.Fatalf("the copy of the diagnostics met the limit: %v", err)
	}
	if calls != 1 {
		t.Fatal("warm parse should reuse memo before publication")
	}
	if d.memo.empty() {
		t.Fatal("the published parse dropped its memo")
	}
}

type diagnosticCancelContext struct {
	context.Context
	done  chan struct{}
	polls int
}

func (c *diagnosticCancelContext) Done() <-chan struct{} { return c.done }
func (c *diagnosticCancelContext) Err() error {
	c.polls++
	if c.polls == 4 {
		close(c.done)
	}
	if c.polls >= 4 {
		return context.Canceled
	}
	return nil
}

func TestDocumentDiagnosticPublicationCancellation(t *testing.T) {
	r := &Rule{Id: 0, Name: "main", Memo: true, DocMemo: true, Seen: -1}
	r.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		p.Pos = 1
		p.PushRecovered(&sxirvalue.SyntaxError{Expected: make([]string, 2048)})
		return p.buildNode(valueimpl.NewData(valueimpl.ErrorKind, 0, 1, 0)), true
	}
	d := testDocumentState(r, "x", sxirinput.CodePoints)
	normal := parseOptions{maxDepth: defaultMaxDepth, controls: true}
	if _, err := d.parse(normal); err == nil {
		t.Fatal("missing recovered diagnostic")
	}
	ctx := &diagnosticCancelContext{Context: context.Background(), done: make(chan struct{})}
	o := normal
	o.context = ctx
	out, err := d.parse(o)
	if out != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("diagnostic cancellation: %v %v", out, err)
	}
	if !d.memo.empty() {
		t.Fatal("cancelled publication retained memo")
	}
}

// defaultMaxDepth is the rule-call limit of the test grammars.
const defaultMaxDepth = 100_000

// testDocumentState gives root a grammar with the fixed expectations and
// returns a document state for it.
func testDocumentState(root *Rule, text string, unit sxirinput.PositionUnit) *documentState {
	g := NewGrammar(defaultMaxDepth)
	g.Descs = []string{"any", "begin input", "end input", "begin line", "end line"}
	root.g = g
	return newDocumentState(root, text, unit)
}

// TestDocumentLimitInsideCallThenParseEqualsFresh interrupts a Document parse by its compute limit at
// every event of an edited parse, inside the rule calls included, and checks that the next parse of
// the Document gives what a parse of a fresh Document gives.
func TestDocumentLimitInsideCallThenParseEqualsFresh(t *testing.T) {
	text := "aaaaaaaa"
	edited := text[:4] + "a" + text[4:]
	o := parseOptions{maxDepth: defaultMaxDepth, controls: true}
	// The rules count a unit at each evaluation, as a generated parser counts its events, so that a
	// limit stops the parse inside a call.
	rules := func() *Rule {
		main, item := documentTestRules()
		for _, r := range []*Rule{main, item} {
			body := r.Body
			r.Body = func(p *Parser, min int) (*valueimpl.Node, bool) {
				p.unitsSized(1)
				return body(p, min)
			}
		}
		return main
	}
	fresh := func() *valueimpl.Node {
		main := rules()
		n, err := testDocumentState(main, edited, sxirinput.CodePoints).parse(o)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	want := documentNodeString(fresh())
	interrupted := 0
	for budget := uint64(1); ; budget++ {
		main := rules()
		d := testDocumentState(main, text, sxirinput.CodePoints)
		if _, err := d.parse(o); err != nil {
			t.Fatal(err)
		}
		if err := d.edit(4, 4, "a"); err != nil {
			t.Fatal(err)
		}
		limited := o
		limited.limits = sxirruntime.Limits{Compute: budget}
		if _, err := d.parse(limited); err == nil {
			break
		} else if !errors.Is(err, sxirruntime.ErrLimit) {
			t.Fatalf("budget %d: %v", budget, err)
		}
		interrupted++
		got, err := d.parse(o)
		if err != nil {
			t.Fatalf("budget %d: the parse after the interruption: %v", budget, err)
		}
		if s := documentNodeString(got); s != want {
			t.Fatalf("budget %d: the parse after the interruption gives\n%s\na fresh Document\n%s", budget, s, want)
		}
	}
	if interrupted < len(edited) {
		t.Fatalf("%d budgets interrupted the parse, want at least one per rule call", interrupted)
	}
}

// resolvedElems returns the elements of the value x as a reader sees them: each under the distance
// at which x and its list place it.
func resolvedElems(x *valueimpl.Node) []*valueimpl.Node {
	t, d := valueimpl.Follow(x, 0)
	if t == nil {
		return nil
	}
	return D(t).MaterializeElemsAt(d, valueimpl.ShiftHeap)
}

// documentNodeString lists the kinds and spans of a tree.
func documentNodeString(n *valueimpl.Node) string {
	if n == nil {
		return "nil"
	}
	s := fmt.Sprintf("(%v %d-%d", sxirvalue.NodeOf(n).Kind(), n.Start(), n.End())
	for _, c := range resolvedElems(n) {
		s += " " + documentNodeString(c)
	}
	return s + ")"
}

// TestCallDocumentRestoresOnPanic checks that a Document call restores the enclosing call's
// examined end when its rule panics, memoized and not: the enclosing call keeps the farther end,
// which here is its own.
func TestCallDocumentRestoresOnPanic(t *testing.T) {
	for _, memo := range []bool{true, false} {
		r := &Rule{Id: 0, Name: "main", Memo: memo, DocMemo: memo, Seen: -1}
		r.Body = func(*Parser, int) (*valueimpl.Node, bool) { panic(fatal{err: sxirruntime.ErrLimit}) }
		d := testDocumentState(r, "abc", sxirinput.CodePoints)
		p := &Parser{unit: d.unit, MaxDepth: defaultMaxDepth}
		p.setGrammar(d.root.g)
		p.Document, p.memo = d, d.memo
		p.useDocumentInput(d)
		p.Pos, p.docExamined = 1, 3
		func() {
			defer func() {
				if x := recover(); x == nil {
					t.Fatalf("memo=%v: the call did not panic", memo)
				}
			}()
			p.callDocument(r, 0)
		}()
		if p.docExamined != 3 {
			t.Errorf("memo=%v: the panic left the examined end %d, want 3", memo, p.docExamined)
		}
	}
}

// TestDocumentMoveShiftsCancelOut checks the normal form of shifts across edits whose shifts cancel
// out: a value that one edit shifted is placed under one shift, the shift that a later edit adds to
// it composes into one shift object, never a shift of a shift, and when the sum is 0 the value is
// its bare stored node again. A value that shares a node with it, reused after both edits, is its
// stored node, and the shared node stays as it was.
func TestDocumentMoveShiftsCancelOut(t *testing.T) {
	if !documentShifts {
		t.Skip("the reference build copies reused values, whose transcripts the reference tests compare")
	}
	shared := nodeOfData(new(valueimpl.NewData(valueimpl.MatchKind, 5, 6, 0)))
	first := nodeOfData(dataOf(valueimpl.NewData(valueimpl.ListKind, 5, 6, 0).WithElems([]*valueimpl.Node{shared})))
	second := nodeOfData(dataOf(valueimpl.NewData(valueimpl.ListKind, 5, 6, 0).WithElems([]*valueimpl.Node{shared})))
	// Two insertions before the values: the first adds two positions, the second removes them.
	log := []documentEdit{{start: 0, end: 0, delta: 2, shift: 2}, {start: 0, end: 2, delta: -2, shift: -2}}
	a := movedEntry(first, 2)
	p := &Parser{Document: &documentState{}, edits: log[:1], gen: 1}
	p.documentMove(a)
	if !a.value().IsShift() || valueimpl.Target(a.value()) != first || a.value().Start() != 7 || resolvedElems(a.value())[0].Start() != 7 || D(shared).Start != 5 {
		t.Fatalf("after the first edit: the value is a shift %v at %d, the shared node stored at %d", a.value().IsShift(), a.value().Start(), D(shared).Start)
	}
	shifted := a.value()
	a.advance(1, -2)
	p = &Parser{Document: &documentState{}, edits: log, gen: 2}
	p.documentMove(a)
	if a.value() != first || a.shift() != 0 {
		t.Fatalf("after the second edit: the value is %v, want the bare stored node", a.value())
	}
	a = movedEntry(shifted, 3)
	p.documentMove(a)
	if !a.value().IsShift() || valueimpl.Target(a.value()) != first || a.value().Start() != 10 {
		t.Fatalf("a shift of a shifted value: target kept %v, at %d, want the stored node at 10", valueimpl.Target(a.value()) == first, a.value().Start())
	}
	b := movedEntry(second, 0)
	p.documentMove(b)
	if b.value() != second || D(second).Start != 5 || D(shared).Start != 5 || D(shared).End != 6 {
		t.Fatalf("after both edits: value %v at %d, shared node at [%d,%d)", b.value() == second, D(second).Start, D(shared).Start, D(shared).End)
	}
}

// TestDocumentMovePlacesAShiftOnce checks that a hit takes the shift of an entry whose extension stays for
// another field, a present set too wide for the cell: a later hit returns the same value.
func TestDocumentMovePlacesAShiftOnce(t *testing.T) {
	if !documentShifts {
		t.Skip("the reference build copies reused values, whose transcripts the reference tests compare")
	}
	e := movedEntry(nodeOfData(new(valueimpl.NewData(valueimpl.MatchKind, 5, 6, 0))), 2)
	e.setPresent(1 << memoSideBits)
	p := &Parser{Document: &documentState{}, edits: []documentEdit{{start: 0, end: 0, delta: 2, shift: 2}}, gen: 1}
	p.documentMove(e)
	placed := e.value()
	if e.ext() == nil || e.shift() != 0 || placed.Start() != 7 {
		t.Fatalf("the first hit left the shift %d and a value at %d, want 0 and 7 in an extension (%v)", e.shift(), placed.Start(), e.ext() != nil)
	}
	if p.documentMove(e); e.value() != placed {
		t.Fatalf("the second hit placed the value again, at %d", e.value().Start())
	}
}

// TestDocumentShiftIsOneStep checks that placing a shift, for a memo hit, is one step of the
// Document's work, as in the engine: a poll that stops the parse at the step leaves the entry and its
// value as they were, the step counts no unit, and a value-less entry takes no step; a span of run
// elements takes none of its own.
func TestDocumentShiftIsOneStep(t *testing.T) {
	if !documentShifts {
		t.Skip("the reference build copies reused values, whose transcripts the reference tests compare")
	}
	root := nodeOfData(dataOf(valueimpl.NewData(valueimpl.ListKind, 1, 6, 0).WithElems([]*valueimpl.Node{nodeOfData(new(valueimpl.NewData(valueimpl.MatchKind, 2, 3, 0)))})))
	// parser returns a parser whose next poll observes the context after polls steps, and the
	// observations of the context so far; with cancel, the next observation stops the parse.
	parser := func(cancel bool, polls uint64) (*Parser, *pollCounter, int) {
		ctx := &pollCounter{Context: context.Background(), done: make(chan struct{})}
		p := &Parser{Document: &documentState{}}
		p.startUnits(prepareOptions(parseOptions{controls: true, context: ctx, limits: sxirruntime.Limits{Compute: sxirruntime.Unlimited}}, 0, false))
		if cancel {
			ctx.cancelAt = ctx.polls + 1
		}
		p.units.polls = polls
		return p, ctx, ctx.polls
	}
	p, _, _ := parser(true, budgetCheckInterval-1)
	e := movedEntry(root, 10)
	var err error
	func() {
		defer func() {
			if x := recover(); x != nil {
				err = x.(fatal).err
			}
		}()
		p.documentMove(e)
	}()
	if !errors.Is(err, context.Canceled) || e.value() != root || e.shift() != 10 {
		t.Fatalf("a stop at the shift's step: %v, the entry changed %v", err, e.value() != root || e.shift() != 10)
	}
	p, ctx, observed := parser(false, 0)
	p.documentMove(e)
	if p.units.polls != 1 || ctx.polls != observed || p.Units != 0 || e.value().Start() != 11 || e.shift() != 0 {
		t.Fatalf("the shift took %d steps and %d units, reads at %d", p.units.polls, p.Units, e.value().Start())
	}
	empty := movedEntry(nil, 3)
	p.documentMove(empty)
	if p.units.polls != 1 {
		t.Fatalf("a value-less entry took %d steps", p.units.polls-1)
	}
	// A span of run elements is taken whole: its list shares the span under one shift, so taking it
	// takes no step beyond the one of its replay (runReplay), and the reference build of R190 one for
	// each element after the first.
	r := &RunState{old: &runOld{rec: &runRecord{elems: []runElem{{start: 4, end: 5}, {start: 5, end: 6}, {start: 6, end: 8}}}}}
	p.runTakeSpan(r, 0, 3, 2, 2, 0)
	want := uint64(1)
	if flatDocumentRuns {
		want += 2
	}
	if p.units.polls != want || p.Units != 0 || r.oldParts().At(2).start != 6 {
		t.Fatalf("a span of 3 run elements took %d steps and %d units, its last element starts at %d", p.units.polls-1, p.Units, r.oldParts().At(2).start)
	}
	// The replay of the span (runReplay) is the step that the span takes, at which a cancellation is
	// observed, whatever the span's length.
	before := p.units.polls
	p.runReplay(r, 0, 3, 0, 0, 0)
	if got := p.units.polls - before; got != want || p.Units != 0 || r.Count != 3 || p.Pos != 8 {
		t.Fatalf("the replay of a span of 3 run elements took %d steps and %d units, counted %d elements and ended at %d", got, p.Units, r.Count, p.Pos)
	}
}

// TestDocumentReuseRestartsWithTheLog checks that a Document whose edit log is full parses without
// its memo, and that the parses after that reuse values at the positions of a parse from scratch.
func TestDocumentReuseRestartsWithTheLog(t *testing.T) {
	defer func(n int) { maxDocumentEdits = n }(maxDocumentEdits)
	maxDocumentEdits = 2
	main, _ := documentTestRules()
	d := testDocumentState(main, "aa", sxirinput.CodePoints)
	o := parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}
	for i := range 6 {
		if i > 0 {
			if err := d.edit(0, 0, "a"); err != nil {
				t.Fatal(err)
			}
		}
		root, err := d.parse(o)
		if err != nil {
			t.Fatalf("parse %d: %v", i, err)
		}
		// The edit at i == 3 finds the log full: that parse starts from scratch.
		if reused := d.stats.Reused != 0; reused != (i > 0 && i != 3) {
			t.Fatalf("parse %d: %d reused, edit log of %d", i, d.stats.Reused, len(d.edits))
		}
		for j, c := range resolvedElems(root) {
			if c.Start() != j || c.End() != j+1 {
				t.Fatalf("parse %d: child %d at [%d,%d)", i, j, c.Start(), c.End())
			}
		}
	}
}

// TestDocumentMoveMovesEveryValue checks that a hit places a value of nodes and basic values, and
// one whose node holds a host value alike, under the entry's shift, that a node that the value holds
// twice reads as one reference at its new position, and that no node changes.
func TestDocumentMoveMovesEveryValue(t *testing.T) {
	if !documentShifts {
		t.Skip("the reference build copies reused values, whose transcripts the reference tests compare")
	}
	leaf := func(box any) *valueimpl.Node {
		return nodeOfData(new(valueimpl.NewData(valueimpl.MatchKind, 1, 2, 0).WithBox(box)))
	}
	// A root of three children, two distinct leaves of which one is held twice, and a field.
	build := func(box any) (root, a *valueimpl.Node) {
		a, b := leaf(nil), leaf(box)
		return nodeOfData(dataOf(valueimpl.NewData(valueimpl.ListKind, 1, 2, 0).WithFields(valueimpl.Fields{{Name: "x", Value: "v"}}).WithElems([]*valueimpl.Node{a, b, a}))), a
	}
	for _, c := range []struct {
		name string
		box  any
	}{
		{"basic", nil},
		{"host value", []int{1}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := &Parser{Document: &documentState{}, edits: []documentEdit{{start: 0, end: 0, delta: 1, shift: 1}}, gen: 1}
			root, a := build(c.box)
			e := movedEntry(root, 1)
			if !p.documentMove(e) {
				t.Fatal("the move refused the value")
			}
			if e.shift() != 0 || valueimpl.Target(e.value()) != root {
				t.Fatalf("entry shift %d, holds the root %v", e.shift(), valueimpl.Target(e.value()) == root)
			}
			elems := resolvedElems(e.value())
			for i, n := range append([]*valueimpl.Node{e.value()}, elems...) {
				if n.Start() != 2 || n.End() != 3 {
					t.Fatalf("node %d at [%d,%d), want [2,3)", i, n.Start(), n.End())
				}
			}
			t0, d0 := valueimpl.Follow(elems[0], 0)
			t2, d2 := valueimpl.Follow(elems[2], 0)
			if t0 != a || t0 != t2 || d0 != d2 {
				t.Fatal("the node that the value holds twice reads as two references")
			}
			for i, n := range []*valueimpl.Node{root, a, valuetest.At(D(root).Elem(1))} {
				if D(n).Start != 1 || D(n).End != 2 {
					t.Fatalf("stored node %d at [%d,%d), want it unchanged at [1,2)", i, D(n).Start, D(n).End)
				}
			}
		})
	}
}

// TestDocumentMoveKeepsSharedNodesShared checks that a reused result that holds a node twice, as a
// child and as a field, holds it as one reference at its new position, and that the reuse shares the
// stored nodes with the result of the parse before the edit, which keeps its positions.
func TestDocumentMoveKeepsSharedNodesShared(t *testing.T) {
	if !documentShifts {
		t.Skip("the reference build copies reused values, whose transcripts the reference tests compare")
	}
	item := &Rule{Id: 1, Name: "item", Memo: true, DocMemo: true, Seen: -1}
	item.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		return p.MatchLiteral([]rune("a"), "a", IdAny, true)
	}
	pair := &Rule{Id: 2, Name: "pair", Memo: true, DocMemo: true, Seen: -1}
	pair.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		start := p.Pos
		v, ok := p.Call(item, 0)
		if !ok {
			return nil, false
		}
		return p.buildNode(valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), 0).WithFields(valueimpl.Fields{{Name: "x", Value: v}}).WithElems([]*valueimpl.Node{v})), true
	}
	main := &Rule{Id: 0, Name: "main", Memo: true, DocMemo: true, Seen: -1}
	main.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		start := p.Pos
		for {
			if _, ok := p.MatchLiteral([]rune("b"), "b", IdAny, true); !ok {
				break
			}
		}
		v, ok := p.Call(pair, 0)
		if !ok || !p.AtEnd() {
			return nil, false
		}
		return p.buildNode(valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), 0).WithElems([]*valueimpl.Node{v})), true
	}
	d := testDocumentState(main, "ba", sxirinput.CodePoints)
	o := parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}
	first, err := d.parse(o)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.edit(0, 0, "b"); err != nil {
		t.Fatal(err)
	}
	second, err := d.parse(o)
	if err != nil || d.stats.Reused == 0 {
		t.Fatalf("the pair is not reused: err %v, stats %+v", err, d.stats)
	}
	var p Parser
	pairOf := func(root *valueimpl.Node) (*valueimpl.Node, *valueimpl.Node, *valueimpl.Node) {
		pr := resolvedElems(root)[0]
		field, _ := p.nodeField(pr, "x")
		return pr, resolvedElems(pr)[0], field.(*valueimpl.Node)
	}
	ref := func(x *valueimpl.Node) [2]any {
		t, d := valueimpl.Follow(x, 0)
		return [2]any{t, d}
	}
	pr, child, field := pairOf(second)
	if ref(child) != ref(field) {
		t.Fatal("the reused pair holds two references to the node that it held once")
	}
	if pr.Start() != 2 || child.Start() != 2 || child.End() != 3 {
		t.Fatalf("reused pair [%d,%d), node [%d,%d); want [2,3), [2,3)", pr.Start(), pr.End(), child.Start(), child.End())
	}
	// The reuse shares the stored pair with the result of the parse before the edit, which keeps the
	// positions of its text.
	pr0, child0, field0 := pairOf(first)
	if valueimpl.Target(pr0) != valueimpl.Target(pr) || ref(child0) != ref(field0) || valueimpl.Target(child0) != valueimpl.Target(child) {
		t.Fatal("the reused pair is not the pair of the parse before the edit")
	}
	if pr0.Start() != 1 || child0.Start() != 1 || child0.End() != 2 {
		t.Fatalf("the earlier pair reads [%d,%d), node [%d,%d); want [1,2), [1,2)", pr0.Start(), pr0.End(), child0.Start(), child0.End())
	}
}

// TestDocumentKeepsTheChildStack checks that a Node parse of a Document leaves its stack of repetition
// values to the next parse, empty and holding no value, that CacheStats reports its storage, and that
// ResetHistory drops it.
func TestDocumentKeepsTheChildStack(t *testing.T) {
	item := &Rule{Id: 1, Name: "item", Memo: true, DocMemo: true, Seen: -1}
	item.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		return p.MatchLiteral([]rune("a"), "a", IdAny, true)
	}
	main := &Rule{Id: 0, Name: "main", Memo: true, DocMemo: true, Seen: -1}
	main.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		start, base := p.Pos, len(p.KidStack)
		for {
			v, ok := p.Call(item, 0)
			if !ok {
				break
			}
			p.KidStack = append(p.KidStack, v)
		}
		if !p.AtEnd() {
			p.DropKids(base)
			return nil, false
		}
		return p.buildNode(valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), 0).WithElems(p.Kids(base))), true
	}
	d := testDocumentState(main, strings.Repeat("a", 100), sxirinput.CodePoints)
	o := parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}
	for i := range 2 {
		if n, err := d.parse(o); err != nil || D(n).Len() != 100+i {
			t.Fatalf("parse %d: %v, %v", i, n, err)
		}
		if len(d.kids) != 0 || cap(d.kids) < 100 {
			t.Fatalf("parse %d keeps a stack of %d values and capacity %d, want 0 and at least 100", i, len(d.kids), cap(d.kids))
		}
		for j, v := range d.kids[:cap(d.kids)] {
			if v != nil {
				t.Fatalf("parse %d: the kept stack holds a value at %d", i, j)
			}
		}
		if want := uint64(cap(d.kids)) * 8; d.kidsBytes() != want {
			t.Fatalf("parse %d: the kept stack reports %d bytes, want %d", i, d.kidsBytes(), want)
		}
		if err := d.edit(0, 0, "a"); err != nil {
			t.Fatal(err)
		}
	}
	d.resetHistory()
	if d.kids != nil {
		t.Fatalf("ResetHistory keeps the child stack")
	}
}

// TestDocumentLimitAfterMovesThenEditsEqualsFresh interrupts by its compute limit, at every event, a
// Document parse after an edit before the whole text, which places the reused results under shifts
// (documentMove) as it reaches them, and checks that the parse after the interruption and the parses
// after two more edits give what parses of fresh Documents of the same texts give, and that the tree
// of the parse before the edit keeps its positions: the interrupted parse changed no node of it.
func TestDocumentLimitAfterMovesThenEditsEqualsFresh(t *testing.T) {
	o := parseOptions{maxDepth: defaultMaxDepth, controls: true}
	rules := func() *Rule {
		main, item := documentTestRules()
		for _, r := range []*Rule{main, item} {
			body := r.Body
			r.Body = func(p *Parser, min int) (*valueimpl.Node, bool) {
				p.unitsSized(1)
				return body(p, min)
			}
		}
		return main
	}
	fresh := func(text string) string {
		n, err := testDocumentState(rules(), text, sxirinput.CodePoints).parse(o)
		if err != nil {
			t.Fatal(err)
		}
		return documentNodeString(n)
	}
	type edit struct {
		start, end int
		text       string
	}
	// The first edit shifts every reused item; the later ones delete before and insert after items
	// that the interrupted parse shifted.
	edits := []edit{{0, 0, "a"}, {2, 4, ""}, {5, 5, "aa"}}
	text := "aaaaaaaa"
	var want []string
	for _, e := range edits {
		text = text[:e.start] + e.text + text[e.end:]
		want = append(want, fresh(text))
	}
	interrupted := 0
	for budget := uint64(1); ; budget++ {
		d := testDocumentState(rules(), "aaaaaaaa", sxirinput.CodePoints)
		first, err := d.parse(o)
		if err != nil {
			t.Fatal(err)
		}
		if err := d.edit(edits[0].start, edits[0].end, edits[0].text); err != nil {
			t.Fatal(err)
		}
		limited := o
		limited.limits = sxirruntime.Limits{Compute: budget}
		if _, err := d.parse(limited); err == nil {
			break
		} else if !errors.Is(err, sxirruntime.ErrLimit) {
			t.Fatalf("budget %d: %v", budget, err)
		}
		interrupted++
		// The items of the first parse are the reused results, which the interrupted parse shares.
		for j, c := range resolvedElems(first) {
			if c.Start() != j {
				t.Fatalf("budget %d: item %d of the parse before the edit moved to %d", budget, j, c.Start())
			}
		}
		for i, e := range edits {
			if i > 0 {
				if err := d.edit(e.start, e.end, e.text); err != nil {
					t.Fatal(err)
				}
			}
			got, err := d.parse(o)
			if err != nil {
				t.Fatalf("budget %d, edit %d: %v", budget, i, err)
			}
			if s := documentNodeString(got); s != want[i] {
				t.Fatalf("budget %d, edit %d: the Document gives\n%s\na fresh Document\n%s", budget, i, s, want[i])
			}
		}
	}
	if interrupted == 0 {
		t.Fatal("no budget interrupted the parse")
	}
}

// TestDocumentMoveCopiesEmptyNodesPerMove checks the empty node of an insertion point: an empty node
// that two values hold, placed under different shifts, reads at the position of each, as two
// references, and the node itself stays as it was.
func TestDocumentMoveCopiesEmptyNodesPerMove(t *testing.T) {
	if !documentShifts {
		t.Skip("the reference build copies reused values, whose transcripts the reference tests compare")
	}
	empty := nodeOfData(new(valueimpl.NewData(valueimpl.MatchKind, 3, 3, 0)))
	a := nodeOfData(dataOf(valueimpl.NewData(valueimpl.ListKind, 3, 3, 0).WithElems([]*valueimpl.Node{empty})))
	b := nodeOfData(dataOf(valueimpl.NewData(valueimpl.ListKind, 3, 3, 0).WithElems([]*valueimpl.Node{empty})))
	p := &Parser{Document: &documentState{}, edits: []documentEdit{{start: 0, end: 0, delta: 2, shift: 2}}, gen: 1}
	ea := movedEntry(a, 1)
	eb := movedEntry(b, 2)
	p.documentMove(ea)
	p.documentMove(eb)
	for _, c := range []struct {
		e     memoHit[*valueimpl.Node]
		shift int
	}{{ea, 1}, {eb, 2}} {
		k := resolvedElems(c.e.value())[0]
		if c.e.value().Start() != 3+c.shift || valueimpl.Target(k) != empty || k.Start() != 3+c.shift || k.End() != 3+c.shift {
			t.Fatalf("shift %d: value at %d, its empty child at [%d,%d)", c.shift, c.e.value().Start(), k.Start(), k.End())
		}
	}
	if D(empty).Start != 3 || D(a).Start != 3 || D(b).Start != 3 {
		t.Fatal("a shift modified a node")
	}
}

// TestDocumentMoveReplaysShiftsPerMove checks that each entry places its value under its own shift:
// of two values on either side of an edit, the one before it, whose shift is 0, is its bare stored
// node, and the one after it reads moved by the edit.
func TestDocumentMoveReplaysShiftsPerMove(t *testing.T) {
	before := nodeOfData(new(valueimpl.NewData(valueimpl.MatchKind, 10, 11, 0)))
	after := nodeOfData(new(valueimpl.NewData(valueimpl.MatchKind, 100, 101, 0)))
	log := []documentEdit{{start: 0, end: 0, delta: 0, shift: 0}, {start: 50, end: 50, delta: 5, shift: 5}}
	p := &Parser{Document: &documentState{}, edits: log, gen: 2}
	ea := movedEntry(before, 0)
	eb := movedEntry(after, 5)
	p.documentMove(ea)
	p.documentMove(eb)
	if ea.value() != before || eb.value().Start() != 105 || eb.value().End() != 106 || D(after).Start != 100 {
		t.Fatalf("the values before and after the edit are %v and at [%d,%d), want the bare node and [105,106)", ea.value() == before, eb.value().Start(), eb.value().End())
	}
}

// TestDocumentCountsTheTrueSizes checks that the memory count of a Document holds the true sizes of the
// records of the memo and of the kept child stack: the chunks in use of each kind of record at its size,
// and the stack only in the parse that holds it, at the most it holds at once: the Document reports its
// storage (kidsBytes) and counts none of it between parses.
func TestDocumentCountsTheTrueSizes(t *testing.T) {
	var during []string
	parses := 0
	item := &Rule{Id: 1, Name: "item", Memo: true, DocMemo: true, Seen: -1}
	item.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		return p.MatchLiteral([]rune("a"), "a", IdAny, true)
	}
	main := &Rule{Id: 0, Name: "main", Memo: true, DocMemo: true, Seen: -1}
	main.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		if d := p.Document; d.kids != nil || d.retainedBytes() != d.memo.chargedBytes()+d.historyBytes() {
			during = append(during, fmt.Sprintf("parse %d: the Document keeps a stack of capacity %d during the parse, or counts it", parses, cap(d.kids)))
		}
		if parses > 0 && cap(p.KidStack) < 300 {
			during = append(during, fmt.Sprintf("parse %d: the parse holds a stack of capacity %d, not the kept one", parses, cap(p.KidStack)))
		}
		start, base := p.Pos, len(p.KidStack)
		for {
			v, ok := p.Call(item, 0)
			if !ok {
				break
			}
			p.KidStack = append(p.KidStack, v)
		}
		if !p.AtEnd() {
			p.DropKids(base)
			return nil, false
		}
		return p.buildNode(valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), 0).WithElems(p.Kids(base))), true
	}
	d := testDocumentState(main, strings.Repeat("a", 300), sxirinput.CodePoints)
	o := parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}
	for i := range 3 {
		if _, err := d.parse(o); err != nil {
			t.Fatal(err)
		}
		parses++
		m := d.memo
		held := m.doc.bytes() + cellBytes(&m.cells) + slabBytes(&m.exts) + slabBytes(&m.rares)
		if len(m.cells.blocks) == 0 || m.tableBytes() != held {
			t.Fatalf("parse %d: the memo counts %d bytes, its records take %d", i, m.tableBytes(), held)
		}
		if want := uint64(cap(d.kids)) * uint64(unsafe.Sizeof((*valueimpl.Node)(nil))); d.kidsBytes() != want || want == 0 {
			t.Fatalf("parse %d: the kept stack reports %d bytes, its size is %d", i, d.kidsBytes(), want)
		}
		if err := d.edit(0, 0, "a"); err != nil {
			t.Fatal(err)
		}
	}
	if during != nil {
		t.Fatal(strings.Join(during, "\n"))
	}
}

// slabBytes returns the bytes of the chunks of s in use, from the chunks themselves.
func slabBytes[T any](s *memoSlab[T]) (n uint64) {
	for _, c := range s.chunks[:s.inUse] {
		n += uint64(cap(c)) * uint64(unsafe.Sizeof(c[0]))
	}
	return n
}

// cellBytes is slabBytes for the cells and the values beside them.
func cellBytes[V any](s *memoCells[V]) (n uint64) {
	for i := range s.kinds {
		k := &s.kinds[i]
		for j, c := range k.cells[:k.inUse] {
			n += uint64(cap(c)) * uint64(unsafe.Sizeof(c[0]))
			if i == 1 {
				n += uint64(cap(k.vals[j])) * uint64(unsafe.Sizeof(*new(V)))
			}
		}
	}
	return n
}

// TestDocumentEarlierTreesKeepTheirPositions checks that a later parse changes no node of an earlier
// tree. Groups of items are reused across edits in other groups and shifted by edits before them, and
// hold items built and reused in other parses than their own: after each parse, the tree is that of
// a fresh Document, and every tree of an earlier parse reads as it did when its parse returned it.
func TestDocumentEarlierTreesKeepTheirPositions(t *testing.T) {
	lit := func(p *Parser, s string) bool {
		_, ok := p.MatchLiteral([]rune(s), s, IdAny, true)
		return ok
	}
	rules := func() *Rule {
		item := &Rule{Id: 2, Name: "item", Memo: true, DocMemo: true, Seen: -1}
		item.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) { return p.MatchLiteral([]rune("a"), "a", IdAny, true) }
		group := &Rule{Id: 1, Name: "group", Memo: true, DocMemo: true, Seen: -1}
		group.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
			start := p.Pos
			if !lit(p, "(") {
				return nil, false
			}
			var items []*valueimpl.Node
			for {
				v, ok := p.Call(item, 0)
				if !ok {
					break
				}
				items = append(items, v)
			}
			if !lit(p, ")") {
				return nil, false
			}
			return p.buildNode(valueimpl.NewData(valueimpl.ListKind, int32(start), int32(p.Pos), 0).WithElems(items)), true
		}
		main := &Rule{Id: 0, Name: "main", Memo: true, DocMemo: true, Seen: -1}
		main.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
			var groups []*valueimpl.Node
			for {
				v, ok := p.Call(group, 0)
				if !ok {
					break
				}
				groups = append(groups, v)
			}
			if !p.AtEnd() {
				return nil, false
			}
			return p.buildNode(valueimpl.NewData(valueimpl.ListKind, 0, int32(p.Pos), 0).WithElems(groups)), true
		}
		return main
	}
	o := parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}
	text := "(aa)(aa)(aa)"
	d := testDocumentState(rules(), text, sxirinput.CodePoints)
	edits := []struct {
		start, end int
		text       string
	}{
		{2, 2, "a"}, {0, 0, "(a)"}, {10, 10, "a"}, {4, 5, ""}, {0, 3, ""}, {13, 13, "(a)"}, {1, 1, "aa"}, {6, 6, ""},
	}
	reused := 0
	var earlier []struct {
		root *valueimpl.Node
		text string
	}
	for i := -1; i < len(edits); i++ {
		if i >= 0 {
			e := edits[i]
			text = text[:e.start] + e.text + text[e.end:]
			if err := d.edit(e.start, e.end, e.text); err != nil {
				t.Fatal(err)
			}
		}
		root, err := d.parse(o)
		if err != nil {
			t.Fatalf("parse of %q: %v", text, err)
		}
		reused += d.stats.Reused
		fresh, err := testDocumentState(rules(), text, sxirinput.CodePoints).parse(o)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := documentNodeString(root), documentNodeString(fresh); got != want {
			t.Fatalf("parse of %q: %s, a fresh Document %s", text, got, want)
		}
		for j, e := range earlier {
			if got := documentNodeString(e.root); got != e.text {
				t.Fatalf("parse of %q: the tree of parse %d reads %s, when it was returned %s", text, j, got, e.text)
			}
		}
		earlier = append(earlier, struct {
			root *valueimpl.Node
			text string
		}{root, documentNodeString(root)})
	}
	if reused == 0 {
		t.Fatal("no parse reused a result")
	}
}
