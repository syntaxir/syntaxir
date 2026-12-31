package libgo

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// runTestRules returns the rule main = item* $$, whose repetition resumes its run in a Document parse
// as a generated rule body does (flow.resumeStart and the other resume operations), with item = [ab] ";".
// started, if not nil, is called when the body of main starts, after the parse has prepared its input.
func runTestRules(started func()) *Rule {
	return runTestRulesOf(started, []string{"a;", "b;"}, -1)
}

// runTestRulesOf returns the rule main = item{0,max} item* $$ (main = item* $$ for max -1), whose first
// repetition resumes its run in a Document parse and whose second does not, with item the ordered choice
// of the literals alts. Its value is the list of the first repetition, which, as in a generated Node
// parse, takes the elements it reuses by spans (ResumeTake) and gathers the values of those it evaluates
// on the stack, and, for max >= 0, a sequence of that list and the list of the second repetition.
func runTestRulesOf(started func(), alts []string, max int) *Rule {
	item := &Rule{Id: 1, Name: "item", Memo: true, DocMemo: true, Seen: -1}
	item.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		start := p.Pos
		for _, alt := range alts {
			if _, ok := p.MatchLiteral([]rune(alt), alt, IdAny, true); ok {
				return p.buildNode(valueimpl.NewData(valueimpl.SeqKind, int32(start), int32(p.Pos), 0)), true
			}
		}
		return nil, false
	}
	return runTestRulesFor(started, item, max)
}

// runTestRulesFor is runTestRulesOf with the rule item.
func runTestRulesFor(started func(), item *Rule, max int) *Rule {
	main := &Rule{Id: 0, Name: "main", Memo: true, DocMemo: true, Seen: -1}
	main.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		if started != nil {
			started()
		}
		start, base, count := p.Pos, len(p.KidStack), 0
		on := p.ResumeOn()
		var r *RunState
		if on {
			r = p.ResumeStart(1, 0, max, true, false, true)
		}
		for max < 0 || count < max {
			if on {
				if !p.ResumeMore(r) {
					break
				}
				if n, ok := p.ResumeTake(r); ok {
					count += n
					continue
				}
			}
			m := p.Mark()
			if on {
				p.ResumeBegin(r)
			}
			v, ok := p.Call(item, 0)
			if on {
				p.ResumeEnd(r, ok, v)
			}
			if !ok {
				p.Reset(m)
				break
			}
			p.KidStack = append(p.KidStack, v)
			count++
		}
		var list *valueimpl.Node
		if on {
			p.ResumeFinish(r)
			list = p.ResumeList(r, p.At(start), p.At(p.Pos), 0)
		} else {
			list = p.NewBranch(ListKind, p.At(start), p.At(p.Pos), p.Kids(base), 0)
		}
		if max >= 0 {
			rest := p.Pos
			for {
				m := p.Mark()
				v, ok := p.Call(item, 0)
				if !ok {
					p.Reset(m)
					break
				}
				p.KidStack = append(p.KidStack, v)
			}
			second := p.NewBranch(ListKind, p.At(rest), p.At(p.Pos), p.Kids(base), 0)
			p.KidStack = append(p.KidStack, list, second)
			list = p.NewBranch(SeqKind, p.At(start), p.At(p.Pos), p.Kids(base), 0)
		}
		if !p.AtEnd() {
			return nil, false
		}
		return list, true
	}
	return main
}

// parseAsFromScratch parses the Document d after an edit and requires the tree of a parse of its text
// from scratch with the rule main.
func parseAsFromScratch(t *testing.T, d *documentState, main *Rule, o parseOptions) *valueimpl.Node {
	t.Helper()
	got, err := d.parse(o)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := testDocumentState(main, d.currentText(), sxirinput.CodePoints).parse(o)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(sxirvalue.NodeOf(got))
	b, _ := json.Marshal(sxirvalue.NodeOf(fresh))
	if string(a) != string(b) {
		t.Fatalf("Document %s, parse from scratch %s", a, b)
	}
	return got
}

// A Document reuses the elements of a repetition before an edit and, moved, those after it, and
// returns the tree of a parse from scratch; Stats counts the resumed elements apart from the memo hits.
func TestDocumentResumesRuns(t *testing.T) {
	main := runTestRules(nil)
	text := strings.Repeat("a;", 40)
	d := testDocumentState(main, text, sxirinput.CodePoints)
	o := parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}
	if _, err := d.parse(o); err != nil {
		t.Fatal(err)
	}
	for _, ed := range []struct {
		start, end int
		text       string
	}{{40, 40, "b;"}, {40, 42, ""}, {10, 12, "b;b;"}, {0, 0, "a;"}} {
		if err := d.edit(ed.start, ed.end, ed.text); err != nil {
			t.Fatal(err)
		}
		got, err := d.parse(o)
		if err != nil {
			t.Fatal(err)
		}
		fresh, err := testDocumentState(main, d.currentText(), sxirinput.CodePoints).parse(o)
		if err != nil {
			t.Fatal(err)
		}
		a, _ := json.Marshal(sxirvalue.NodeOf(got))
		b, _ := json.Marshal(sxirvalue.NodeOf(fresh))
		if string(a) != string(b) {
			t.Fatalf("edit %+v: Document %s, parse from scratch %s", ed, a, b)
		}
		s := d.stats
		if s.Resumed < 30 {
			t.Fatalf("edit %+v: resumed %d elements of %d (%+v)", ed, s.Resumed, D(got).Len(), s)
		}
		if st := (&Document{State: d}).Stats(); st.ResumedElements != s.Resumed || st.MemoHits != s.Reused-s.Resumed {
			t.Fatalf("edit %+v: Stats %+v of %+v", ed, st, s)
		}
	}
}

// A run resumes after an edit only at an old element that starts where its next element starts, moved by
// the edit: with item = "ab" / "a" / "b", the b inserted into the element ab at 10 makes the elements ab
// and b, whose ends do not all fall on the starts of old elements.
func TestDocumentRunResyncsOnlyAtElementStarts(t *testing.T) {
	main := runTestRulesOf(nil, []string{"ab", "a", "b"}, -1)
	d := testDocumentState(main, strings.Repeat("ab", 40), sxirinput.CodePoints)
	o := parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}
	if _, err := d.parse(o); err != nil {
		t.Fatal(err)
	}
	if err := d.edit(11, 11, "b"); err != nil {
		t.Fatal(err)
	}
	got := parseAsFromScratch(t, d, main, o)
	if s := d.stats; s.Resumed < 30 {
		t.Fatalf("resumed %d elements of %d (%+v)", s.Resumed, D(got).Len(), s)
	}
}

// A run that resumes the old elements after an edit and then evaluates new ones after them records them in
// the order of the text: with at most 50 elements in the resumed repetition, deleting ten elements of 60
// leaves room for ten new elements after the old run, and the next parse reuses the recorded run.
func TestDocumentRecordsRunsInTextOrder(t *testing.T) {
	main := runTestRulesOf(nil, []string{"a;", "b;"}, 50)
	d := testDocumentState(main, strings.Repeat("a;", 60), sxirinput.CodePoints)
	o := parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}
	if _, err := d.parse(o); err != nil {
		t.Fatal(err)
	}
	if err := d.edit(20, 40, ""); err != nil {
		t.Fatal(err)
	}
	parseAsFromScratch(t, d, main, o)
	if s := d.stats; s.Resumed < 35 {
		t.Fatalf("after the deletion: resumed %d elements (%+v)", s.Resumed, s)
	}
	if err := d.edit(98, 100, "b;"); err != nil {
		t.Fatal(err)
	}
	parseAsFromScratch(t, d, main, o)
	if s := d.stats; s.Resumed < 45 {
		t.Fatalf("after the change at the end: resumed %d elements (%+v)", s.Resumed, s)
	}
}

// countingContext counts the calls of Err once armed, and reports a cancellation from the counted
// call cancelAt on, if it is not zero.
type countingContext struct {
	context.Context
	armed           bool
	calls, cancelAt int
}

func (c *countingContext) Done() <-chan struct{} { return make(chan struct{}) }

func (c *countingContext) Err() error {
	if !c.armed {
		return nil
	}
	c.calls++
	if c.cancelAt != 0 && c.calls >= c.cancelAt {
		return context.Canceled
	}
	return nil
}

// A resumed run counts no unit, but each span of reused elements is a step at which the parse observes
// its context (budget.poll): a cancellation ends a parse that only reuses the prefix of a long run at
// that step, and not only at the checks at the start and the end of the parse, although the reused
// elements do not advance the counter. The reference build of R190 (flatDocumentRuns), which takes the
// elements of a span one at a time, observes the context once for each element, about once each
// interval of reused elements.
func TestDocumentResumedRunObservesCancellation(t *testing.T) {
	// The preparation of the input observes the context too: count only the observations of the
	// parse of main.
	var ctx *countingContext
	main := runTestRules(func() {
		if ctx != nil {
			ctx.armed = true
		}
	})
	n := 20 * int(budgetCheckInterval)
	d := testDocumentState(main, strings.Repeat("a;", n), sxirinput.CodePoints)
	if _, err := d.parse(parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}); err != nil {
		t.Fatal(err)
	}
	if err := d.edit(2*n, 2*n, "b;"); err != nil {
		t.Fatal(err)
	}
	ctx = &countingContext{Context: context.Background()}
	o := parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth, context: ctx, controls: true}
	if _, err := d.parse(o); err != nil {
		t.Fatal(err)
	}
	if d.stats.Resumed < n-1 {
		t.Fatalf("resumed %d of %d elements", d.stats.Resumed, n)
	}
	// The reference build observes the context about once each interval of the reused elements; the
	// default build takes the reused prefix as one span, one step (TestDocumentShiftIsOneStep), and
	// observes it at the steps of the elements it evaluates.
	least := 1
	if flatDocumentRuns {
		least = n / int(budgetCheckInterval)
	}
	if ctx.calls < least {
		t.Fatalf("the context was observed %d times over %d resumed elements, want at least %d", ctx.calls, d.stats.Resumed, least)
	}
	// The same parse with a context that is canceled at an observation in main ends with the
	// cancellation: at the first observation, or, in the reference build, at the fourth, within the
	// reused prefix.
	if err := d.edit(2*n, 2*n+2, ""); err != nil {
		t.Fatal(err)
	}
	cancelAt := 1
	if flatDocumentRuns {
		cancelAt = 4
	}
	ctx = &countingContext{Context: context.Background(), cancelAt: cancelAt}
	o.context = ctx
	if _, err := d.parse(o); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled parse = %v", err)
	}
	if ctx.calls != cancelAt {
		t.Fatalf("the parse went on after the cancellation: %d observations", ctx.calls)
	}
}

// SummarizeAll gives a leaf the summary that combining those of its elements gives.
func TestRunElemsSummary(t *testing.T) {
	rng := rand.New(rand.NewPCG(21, 22))
	for range 2000 {
		elems := make([]runElem, 1+rng.IntN(32))
		var want valueimpl.PartSummary[ExpID]
		for i := range elems {
			e := runElem{start: 10 * i, end: 10*i + 5, from: 10*i - rng.IntN(30), examined: 10*i + rng.IntN(40), far: rng.IntN(4)}
			for range rng.IntN(3) {
				e.exp = append(e.exp, ExpID(rng.IntN(5)))
			}
			if len(e.exp) == 2 && e.exp[0] == e.exp[1] {
				e.exp = e.exp[:1] // a set holds an item once
			}
			elems[i] = e
			want = want.Then(e.Summarize())
		}
		if got := elems[0].SummarizeAll(elems); !reflect.DeepEqual(got, want) {
			t.Fatalf("the summary of %+v is %+v, want %+v", elems, got, want)
		}
	}
}

// A record takes the form that a run searches once, with the list of the values if the run built one: a run of more
// elements than a leaf holds is recorded in it, and that of a shorter run gets it at the first search, not at the
// start of the run that takes it over. Another run that takes the same record over makes nothing.
func TestDocumentRecordTakenOverOnce(t *testing.T) {
	for _, list := range []bool{false, true} {
		for _, n := range []int{8, 32, 33, 64, 65, 5000} {
			p := &Parser{runs: map[runKey]*runRecord{}}
			first := &RunState{J: -1, Count: n, key: runKey{1, 0}}
			for i := range n {
				p.runAdd(first, false, 2*i, 2*i+2, 2*i, 2*i+2, 0, nil, nil)
			}
			p.runRecord(first)
			rec, values := p.runs[first.key], 0
			if list {
				rec.setValues(make([]*valueimpl.Node, n))
				values = n
			}
			if inTree := rec.spans != nil; inTree != (n > 32) || rec.len() != n || rec.listLen() != values {
				t.Fatalf("%d elements: recorded %d and %d values, in a tree %v", n, rec.len(), rec.listLen(), inTree)
			}
			if rec.spans != nil && (rec.vals != nil || runListLen(rec.spans.list) != values) {
				t.Fatalf("%d elements: the record keeps %d values outside the form that a run searches", n, len(rec.vals))
			}
			take := func() *runSpans {
				r := &RunState{J: -1, key: first.key, spare: new(runOld)}
				before := rec.spans
				if started := testing.AllocsPerRun(1, func() { p.runTakeHere(r) }); started != 0 || rec.spans != before || r.oldLen() != n {
					t.Fatalf("%d elements: taking the record over made %v objects", n, started)
				}
				if at := r.oldSeek(0, 2*(n-1)); at != n-1 {
					t.Fatalf("%d elements: the last is found at %d", n, at)
				}
				if got := runListLen(rec.taken().list); got != values || rec.vals != nil {
					t.Fatalf("%d elements: the form that a run searches has %d values, want %d", n, got, values)
				}
				return rec.spans
			}
			spans := take()
			if made := testing.AllocsPerRun(1, func() { rec.taken() }); take() != spans || made != 0 {
				t.Fatalf("%d elements: another run that takes the record over makes %v objects", n, made)
			}
		}
	}
}

// The memory count of a parse counts the list of a run once, as the flat list of its length, both when the run
// evaluated every element and when it reused them: the values that its record keeps in nodes of its own, and the
// spans that it shares, count nothing there.
func TestRunListCountsAsFlatList(t *testing.T) {
	for _, own := range []bool{false, true} {
		for _, n := range []int{1, 8, 32, 33, 400, 5000} {
			parser := func() *Parser {
				p := &Parser{runs: map[runKey]*runRecord{}}
				if own {
					p.own = &ownValues{}
				}
				return p
			}
			p := parser()
			vals := make([]*valueimpl.Node, n)
			for i := range vals {
				vals[i] = new(valueimpl.Node)
			}
			flat := parser()
			flat.Nodes(n)

			first := &RunState{J: -1, Count: n, key: runKey{1, 0}}
			for i := range n {
				p.runAdd(first, false, 2*i, 2*i+2, 2*i, 2*i+2, 0, nil, nil)
			}
			p.runRecord(first)
			rec := p.runs[first.key]
			p.KidStack = append(p.KidStack, vals...)
			p.ResumeList(first, 0, 0, 0)
			if p.memUsed != flat.memUsed {
				t.Fatalf("%d values, own %v: the list of a run that evaluated them counts %d bytes, a flat list %d", n, own, p.memUsed, flat.memUsed)
			}

			p = parser()
			again := &RunState{K: n, J: -1, Count: n, key: first.key}
			again.takeOver(rec)
			p.ResumeList(again, 0, 0, 0)
			if p.memUsed != flat.memUsed {
				t.Fatalf("%d values, own %v: the list of a run that reused them counts %d bytes, a flat list %d", n, own, p.memUsed, flat.memUsed)
			}
		}
	}
}

// Two spans of the same length in one run, as the elements before an edit and those after it can be, have each its
// own summary, in either order and when asked for again.
func TestRunSpanSummary(t *testing.T) {
	const n = 100
	elems := make([]runElem, n)
	for i := range elems {
		elems[i] = runElem{start: 2 * i, end: 2*i + 2, from: 2 * i, examined: 2*i + 3, far: 2*i + 2, exp: []ExpID{ExpID(i % 7)}}
	}
	r := &RunState{J: -1}
	r.takeOver(&runRecord{spans: &runSpans{parts: valueimpl.NewParts[runElem, ExpID](elems)}})
	for _, i := range []int{0, n / 2, 0, 0, n/2 - 1, n / 2} {
		want := elems[0].SummarizeAll(elems[i : i+n/2])
		if got := *r.spanSummary(i, n/2); got.Count != want.Count || got.Start != want.Start || got.From != want.From ||
			got.Examined != want.Examined || got.Far != want.Far || !slices.Equal(got.Exp, want.Exp) {
			t.Fatalf("the summary of %d elements from %d is %+v, want %+v", n/2, i, got, want)
		}
	}
}

// A parse that is canceled after it took a run over keeps no record and no memo entry, so the next parse is
// one of a new Document.
func TestDocumentCanceledTakeOverKeepsNoRecord(t *testing.T) {
	var ctx *countingContext
	main := runTestRules(func() {
		if ctx != nil {
			ctx.armed = true
		}
	})
	n := 20 * int(budgetCheckInterval)
	d := testDocumentState(main, strings.Repeat("a;", n), sxirinput.CodePoints)
	o := parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}
	if _, err := d.parse(o); err != nil {
		t.Fatal(err)
	}
	if err := d.edit(2*n, 2*n, "b;"); err != nil {
		t.Fatal(err)
	}
	ctx = &countingContext{Context: context.Background(), cancelAt: 1}
	canceled := o
	canceled.context, canceled.controls = ctx, true
	if _, err := d.parse(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled parse = %v", err)
	}
	if len(d.runs) != 0 || !d.memo.empty() {
		t.Fatalf("a canceled parse kept %d records, no memo entry %v", len(d.runs), d.memo.empty())
	}
	ctx = nil
	parseAsFromScratch(t, d, main, o)
	if d.stats.Resumed != 0 {
		t.Fatalf("the parse after a cancellation resumed %d elements", d.stats.Resumed)
	}
}

// stretchContext measures the most bytes that a parse allocates between two observations of its context.
type stretchContext struct {
	context.Context
	last, most uint64
}

func (c *stretchContext) Done() <-chan struct{} { return make(chan struct{}) }

func (c *stretchContext) Err() error {
	c.observe()
	return nil
}

func (c *stretchContext) observe() {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	if c.last != 0 {
		c.most = max(c.most, m.TotalAlloc-c.last)
	}
	runtime.ReadMemStats(&m)
	c.last = m.TotalAlloc
}

// The work on the record of a run between two observations of the context does not grow with the run: not while
// a first parse gathers its elements, not at the end of the run, and not when the next parse takes the
// record over. The bytes that the parse allocates show it, since each such step copies what it reads: a copy of
// the run takes 64 bytes for each element, 3.5 MB more for the longer text, and one more level of the tree a few KB.
// The end of a repetition that builds a list copies its values at once in a first parse, as in every parse, so
// that only the next parse is held to the bound then, in which a copy of the values takes 8 bytes for each.
func TestDocumentRunWorkBetweenObservations(t *testing.T) {
	if flatDocumentRuns {
		t.Skip("the reference build copies the array of the elements")
	}
	for _, list := range []bool{false, true} {
		first, next := runStretches(t, list, 8000)
		longFirst, longNext := runStretches(t, list, 64000)
		t.Logf("list %v: bytes between two observations: %d and %d in a first parse, %d and %d in the next", list, first, longFirst, next, longNext)
		const level = 64 << 10
		if !list && longFirst > first+level || longNext > next+level {
			t.Fatalf("list %v: bytes between two observations grow with the run: %d to %d in a first parse, %d to %d in the next",
				list, first, longFirst, next, longNext)
		}
	}
}

// runStretches returns the most bytes that a first parse of n elements allocates between two observations of
// its context, and the most that the parse after an edit in their middle does, for a repetition that builds a list
// or none.
func runStretches(t *testing.T, list bool, n int) (first, next uint64) {
	t.Helper()
	item := &Rule{Id: 1, Name: "item", Seen: -1}
	item.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		p.unitsSized(1)
		start := p.Pos
		if _, ok := p.MatchLiteral([]rune("a;"), "a;", IdAny, true); !ok || !list {
			return nil, ok
		}
		return p.buildNode(valueimpl.NewData(valueimpl.SeqKind, int32(start), int32(p.Pos), 0)), true
	}
	main := &Rule{Id: 0, Name: "main", Memo: true, DocMemo: true, Seen: -1}
	main.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		start := p.Pos
		r := p.ResumeStart(1, 0, -1, true, false, list)
		for {
			if _, ok := p.ResumeTake(r); ok {
				continue
			}
			m := p.Mark()
			p.ResumeBegin(r)
			v, ok := p.Call(item, 0)
			p.ResumeEnd(r, ok, v)
			if !ok {
				p.Reset(m)
				p.ResumeFinish(r)
				break
			}
			if list {
				p.KidStack = append(p.KidStack, v)
			}
		}
		if list {
			return p.ResumeList(r, p.At(start), p.At(p.Pos), 0), p.AtEnd()
		}
		return p.buildNode(valueimpl.NewData(valueimpl.SeqKind, int32(start), int32(p.Pos), 0)), p.AtEnd()
	}
	d := testDocumentState(main, strings.Repeat("a;", n), sxirinput.CodePoints)
	parse := func() uint64 {
		ctx := &stretchContext{Context: context.Background()}
		if _, err := d.parse(parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth, context: ctx, controls: true}); err != nil {
			t.Fatal(err)
		}
		ctx.observe()
		return ctx.most
	}
	first = parse()
	if err := d.edit(n, n+2, "a;"); err != nil {
		t.Fatal(err)
	}
	next = parse()
	if d.stats.Resumed < n-3 {
		t.Fatalf("resumed %d of %d elements", d.stats.Resumed, n)
	}
	return first, next
}

// A Document keeps nothing of what edits removed: pasting a large element into a long list and deleting it again, at
// many places, leaves the heap as it was.
func TestDocumentKeepsNoRemovedValues(t *testing.T) {
	const n, big, rounds = 8000, 4000, 60
	x := &Rule{Id: 2, Name: "x", Seen: -1}
	x.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		start := p.Pos
		_, ok := p.MatchLiteral([]rune("x"), "x", IdAny, true)
		return p.buildNode(valueimpl.NewData(valueimpl.SeqKind, int32(start), int32(p.Pos), 0)), ok
	}
	// item = "a;" / "(" x* ")"
	item := &Rule{Id: 1, Name: "item", Memo: true, DocMemo: true, Seen: -1}
	item.Body = func(p *Parser, _ int) (*valueimpl.Node, bool) {
		start, base := p.Pos, len(p.KidStack)
		if _, ok := p.MatchLiteral([]rune("a;"), "a;", IdAny, true); ok {
			return p.buildNode(valueimpl.NewData(valueimpl.SeqKind, int32(start), int32(p.Pos), 0)), true
		}
		if _, ok := p.MatchLiteral([]rune("("), "(", IdAny, true); !ok {
			return nil, false
		}
		for {
			m := p.Mark()
			v, ok := p.Call(x, 0)
			if !ok {
				p.Reset(m)
				break
			}
			p.KidStack = append(p.KidStack, v)
		}
		_, ok := p.MatchLiteral([]rune(")"), ")", IdAny, true)
		return p.NewBranch(ListKind, p.At(start), p.At(p.Pos), p.Kids(base), 0), ok
	}
	d := testDocumentState(runTestRulesFor(nil, item, -1), strings.Repeat("a;", n), sxirinput.CodePoints)
	parse := func() {
		if _, err := d.parse(parseOptions{unit: sxirinput.CodePoints, maxDepth: defaultMaxDepth}); err != nil {
			t.Fatal(err)
		}
	}
	heap := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	parse()
	pasted := "(" + strings.Repeat("x", big) + ")"
	var with, before uint64
	for round := range rounds {
		at := 2 * ((round*37%(n/32))*32 + 16)
		for _, ed := range []struct {
			end  int
			text string
		}{{at, pasted}, {at + len(pasted), ""}} {
			if err := d.edit(at, ed.end, ed.text); err != nil {
				t.Fatal(err)
			}
			parse()
			if d.stats.Resumed < n-3 {
				t.Fatalf("resumed %d of %d elements", d.stats.Resumed, n)
			}
			if round == 0 && ed.text != "" {
				with = heap()
			}
		}
		if round == 0 {
			before = heap()
		}
	}
	after := heap()
	t.Logf("live heap: %d bytes with the element, %d after the first deletion, %d after the last", with, before, after)
	// The bound is far from what a pasted element takes each time: two of them for all the rounds.
	if with <= before || after > before+2*(with-before) {
		t.Fatalf("the live heap grows from %d to %d bytes over %d pastes and deletions of an element of %d", before, after, rounds, with-before)
	}
	runtime.KeepAlive(d)
}
