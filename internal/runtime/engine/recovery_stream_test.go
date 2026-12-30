//go:build !sxir_budget_controls_reference

package engine_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// The tests of the passes of a parse with recovery enabled whose start rule has a #stream repetition
// (spec/runtime/streaming.md#recovery-in-a-stream): the strict pass keeps the checkpoint of each
// commit point of the repetition, and the recovery pass resumes from the last one, after the
// elements that the strict pass committed, with the strict error leading its errors. A batch parse of
// the rule follows the same rule, so that a stream delivers the elements of the batch value with its
// errors, on every backend.

// streamItems is the grammar of the items of the stream cases: an item that recovers by insertion,
// one that the strict pass takes instead, and one that recovers by a skip.
const streamItems = `
rule item = "a" ";" #missing / "a" "x" / "b" ";" #missing / ("c" ";") #recover(skip=[^;]* ";")`

// streamCases are the start rules with a #stream repetition xs: at the top of the body, after
// captures and a label of the path to it, bounded by #repeat, with an element that can be empty, and
// with no capture.
var streamCases = []recoveryCase{
	{"top", `@start
rule main = xs:item* #stream $$` + streamItems, "main",
		[]string{"", "ax", "axb", "axa;b", "b", "cz;b", "axq", "axcz;", "axaxb", "axbax", "q"}},
	{"path", `@start
rule main = h:"h" "(" w:(xs:item* #stream) ")" $$` + streamItems, "main",
		[]string{"h()", "h(ax)", "h(axb)", "h(axq", "h(axb", "hq", "h(b)"}},
	{"bounded", `@start
rule main = xs:item#repeat(,2) #stream "z" $$` + streamItems, "main",
		[]string{"z", "axz", "axaxz", "axbz", "axaxb", "axaxaxz", "bz"}},
	{"empty element", `@start
rule main = xs:item* #stream "z" $$
rule item = "a" ";" #missing / "a" "x" / "b"?`, "main",
		[]string{"z", "axz", "axbz", "axaz", "axq", "ax"}},
	{"uncaptured", `@start
rule main = item* #stream $$` + streamItems, "main",
		[]string{"axb", "ax", "q"}},
}

var streamBackends = []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative}

// streamOutcome is what a stream parse delivers: the elements, then its error.
type streamOutcome struct {
	elems []string
	err   string
	none  bool // a batch parse that returns no value
}

func (o streamOutcome) String() string {
	return fmt.Sprintf("elements [%s], error %q", strings.Join(o.elems, " "), o.err)
}

// equal reports whether o and w report the same error and deliver the same elements; a stream that
// fails delivers the elements committed before its error, of which a batch parse returns none.
func (o streamOutcome) equal(w streamOutcome) bool {
	return o.err == w.err && (o.none || w.none || strings.Join(o.elems, " ") == strings.Join(w.elems, " "))
}

func nodeJSON(n value.Node) string {
	data, err := json.Marshal(n)
	if err != nil {
		panic(err)
	}
	return string(data)
}

// streamed returns what the stream parse of input delivers.
func streamed(p *engine.Parser, input string, opts ...engine.ParseOption) streamOutcome {
	var o streamOutcome
	err := p.ParseStream(&smallReads{s: input}, func(n value.Node) error {
		o.elems = append(o.elems, nodeJSON(n))
		return nil
	}, opts...)
	if err != nil {
		o.err = err.Error()
	}
	return o
}

// batched returns the elements of the repetition in the batch value of input, which a stream
// delivers, and the error of the parse. The list of the repetition is the capture xs of the value, or
// w, a group that holds only the repetition, when source information records them, and otherwise the
// last element of the value.
func batched(p *engine.Parser, input string, opts ...engine.ParseOption) streamOutcome {
	var o streamOutcome
	n, err := p.Parse(input, opts...)
	if err != nil {
		o.err = err.Error()
	}
	if !n.IsValid() {
		o.none = true
		return o
	}
	list := n.Field("xs")
	if !list.IsValid() {
		list = n.Field("w")
	}
	if !list.IsValid() {
		list = n.Elem(n.Len() - 1)
	}
	for _, e := range list.Elems() {
		o.elems = append(o.elems, nodeJSON(e))
	}
	return o
}

// streamDiffs returns, for every backend, the differences of the stream parse of each input from
// its batch parse and of either from the closure backend's, under the setting mut of the driver,
// with recovery enabled and without it.
func streamDiffs(t *testing.T, c recoveryCase, mut int) (diffs []string) {
	t.Helper()
	p, err := compileTestSource(c.grammar, c.start, enginetest.WithSourceInfo())
	if err != nil {
		t.Fatal(err)
	}
	for _, opts := range [][]engine.ParseOption{recovering, append(recovering[:len(recovering):len(recovering)], engine.WithoutRecovery())} {
		for _, input := range c.inputs {
			var first streamOutcome
			for i, b := range streamBackends {
				q := p.OnBackend(b).WithTuning(state.Tuning{PassMut: mut})
				s, bt := streamed(q, input, opts...), batched(q, input, opts...)
				if !s.equal(bt) {
					diffs = append(diffs, fmt.Sprintf("%s %v %q: the stream delivers %v, the batch parse returns %v", c.name, b, input, s, bt))
				}
				if i == 0 {
					first = bt
				} else if !bt.equal(first) {
					diffs = append(diffs, fmt.Sprintf("%s %v %q: %v, closure %v", c.name, b, input, bt, first))
				}
			}
		}
	}
	return diffs
}

// TestStreamRecoveryMatchesBatch checks that a stream with recovery enabled delivers the elements
// and errors of the batch parse, on valid and invalid inputs, on every backend.
func TestStreamRecoveryMatchesBatch(t *testing.T) {
	t.Parallel()
	for _, c := range streamCases {
		for _, d := range streamDiffs(t, c, 0) {
			t.Error(d)
		}
	}
}

// resumeDiffs returns the differences of the parses with recovery enabled of the inputs that the
// strict pass rejects from the resumption of the recovery pass, under the setting mut of the
// driver: the elements that the strict stream delivers before its error lead the elements of the
// parse with recovery enabled, which reports the strict error first.
func resumeDiffs(t *testing.T, c recoveryCase, mut int) (diffs []string, resumed int) {
	t.Helper()
	p, err := compileTestSource(c.grammar, c.start, enginetest.WithSourceInfo())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range streamBackends {
		q := p.OnBackend(b).WithTuning(state.Tuning{PassMut: mut})
		for _, input := range c.inputs {
			strict := streamed(p.OnBackend(b), input, append(recovering[:len(recovering):len(recovering)], engine.WithoutRecovery())...)
			if strict.err == "" {
				continue
			}
			for _, got := range []streamOutcome{streamed(q, input, recovering...), batched(q, input, recovering...)} {
				if got.none {
					continue
				}
				if len(strict.elems) > 0 {
					resumed++
				}
				if len(got.elems) < len(strict.elems) || strings.Join(got.elems[:len(strict.elems)], " ") != strings.Join(strict.elems, " ") {
					diffs = append(diffs, fmt.Sprintf("%s %v %q: %v does not resume after the strict elements %v", c.name, b, input, got, strict.elems))
				}
				if !strings.HasPrefix(got.err, strict.err) {
					diffs = append(diffs, fmt.Sprintf("%s %v %q: %v does not lead with the strict error %q", c.name, b, input, got, strict.err))
				}
			}
		}
	}
	return diffs, resumed
}

// TestStreamRecoveryResumes checks that the recovery pass resumes after the elements that the
// strict pass committed, in streams and in batch parses, and that a driver that keeps no
// checkpoints or restarts the repetition is caught.
func TestStreamRecoveryResumes(t *testing.T) {
	t.Parallel()
	total := 0
	for _, c := range streamCases {
		diffs, resumed := resumeDiffs(t, c, 0)
		for _, d := range diffs {
			t.Error(d)
		}
		total += resumed
	}
	if total == 0 {
		t.Error("no recovery pass resumes after an element")
	}
	for _, mut := range []int{state.PassNoCheckpoints, state.PassRestartStream} {
		caught := false
		for _, c := range streamCases {
			if diffs, _ := resumeDiffs(t, c, mut); len(diffs) > 0 {
				caught = true
			} else if len(streamDiffs(t, c, mut)) > 0 {
				caught = true
			}
		}
		if !caught {
			t.Errorf("mutant %d not caught", mut)
		}
	}
}

// TestStreamRecoveryGoldens pins the outcome of resumed recovery passes: "axb" keeps the strict
// element "a" "x", which a restarted pass would replace by "a" with an inserted ";", and the bounded
// repetition resumes after the strict element to reach its maximum with an inserted ";".
func TestStreamRecoveryGoldens(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		grammar, input string
		elems          int
	}{
		{streamCases[0].grammar, "axb", 2},
		{streamCases[2].grammar, "axaz", 2},
	} {
		p, err := compileTestSource(tc.grammar, "main", enginetest.WithSourceInfo())
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range streamBackends {
			got := streamed(p.OnBackend(b), tc.input, recovering...)
			t.Logf("%v %q: %v", b, tc.input, got)
			if len(got.elems) != tc.elems || !strings.Contains(got.elems[0], `"x"`) {
				t.Errorf("%v %q: %v", b, tc.input, got)
			}
		}
	}
}

// TestStreamRecoveryUnits checks that a checkpoint charges no units: a stream with recovery enabled
// of an input that the strict pass accepts counts the units of the strict stream.
func TestStreamRecoveryUnits(t *testing.T) {
	t.Parallel()
	for _, c := range streamCases {
		p, err := compileTestSource(c.grammar, c.start, enginetest.WithSourceInfo())
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range streamBackends {
			q := p.OnBackend(b)
			for _, input := range c.inputs {
				var strict, got uint64
				so := streamed(q, input, withUnits(&strict, append(recovering[:len(recovering):len(recovering)], engine.WithoutRecovery()))...)
				if so.err != "" {
					continue
				}
				streamed(q, input, withUnits(&got, recovering)...)
				if got != strict {
					t.Errorf("%s %v %q: %d units, the strict stream %d", c.name, b, input, got, strict)
				}
			}
		}
	}
}

// TestStreamRecoveryDropsStrictDuplicate checks that the first error of the recovery pass equal to
// the strict error is not reported again, in streams and in batch parses, and that a driver that
// reports it is caught.
func TestStreamRecoveryDropsStrictDuplicate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ grammar, input string }{
		{`@start
rule main = xs:item* #stream $$
rule item = ("b" ";") #recover(skip=[^;]* ";")`, "bz;"},
		{`@start
rule main = xs:item* #stream $$
rule item = "b" ";" #missing`, "b"},
	} {
		p, err := compileTestSource(tc.grammar, "main", enginetest.WithSourceInfo())
		if err != nil {
			t.Fatal(err)
		}
		for _, mut := range []int{0, state.PassRecoveryDuplicates} {
			for _, b := range streamBackends {
				q := p.OnBackend(b).WithTuning(state.Tuning{PassMut: mut})
				for _, got := range []streamOutcome{streamed(q, tc.input, recovering...), batched(q, tc.input, recovering...)} {
					t.Logf("mutant %d %v %q: %v", mut, b, tc.input, got)
					n := strings.Count(got.err, "\n") + 1
					if want := 1 + btoi(mut != 0); n != want {
						t.Errorf("mutant %d %v %q: %d errors, want %d: %v", mut, b, tc.input, n, want, got)
					}
				}
			}
		}
	}
}

// TestStreamRecoverySharesStrictMemo checks that the recovery pass of a stream reads the entries
// that the strict pass stored for an adoptable rule at or after the commit point: it returns
// what a pass with a memo of its own returns (state.PassStreamFreshMemo) and counts fewer units.
func TestStreamRecoverySharesStrictMemo(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(`@start
rule main = xs:item* #stream $$
rule item = w:word ";" / w:word "!" #missing
rule word = l l
rule l = [a-z]`, "main")
	if err != nil {
		t.Fatal(err)
	}
	const input = "ab;cd"
	for _, b := range streamBackends {
		q := p.OnBackend(b)
		fresh := q.WithTuning(state.Tuning{PassMut: state.PassStreamFreshMemo})
		var shared, own uint64
		got := streamed(q, input, withUnits(&shared, recovering)...)
		want := streamed(fresh, input, withUnits(&own, recovering)...)
		if !got.equal(want) || got.err == "" {
			t.Errorf("%v: %v, with a memo of its own %v", b, got, want)
		}
		if shared >= own {
			t.Errorf("%v: %d units, with a memo of its own %d", b, shared, own)
		}
	}
}

// strictEntries returns the positions of the first and the last entry of the strict memo that the
// parser of the trace event e reads, and whether it reads any.
func strictEntries(e engine.TraceEvent) (first, last int, ok bool) {
	t := state.TraceParser(e).StrictMemo
	if t == nil {
		return 0, 0, false
	}
	t.EachAt(func(pos int, _ *state.MemoEntry) {
		if !ok {
			first, last, ok = pos, pos, true
		}
		first, last = min(first, pos), max(last, pos)
	})
	return first, last, ok
}

// TestStreamRecoveryDropsStrictMemo checks that the recovery pass of a stream takes no entry of the
// strict memo before the commit point that it resumes at, and that its commits drop the strict
// entries with its own: after a commit it holds none 1024 units or more before the commit point
// (spec/runtime/streaming.md#memory).
func TestStreamRecoveryDropsStrictMemo(t *testing.T) {
	t.Parallel()
	prog := enginetest.MustCompile(t, `rule main = xs:item* #stream $$
rule item = long "!" / word ";" #missing " "
rule long = (word "," / word " ")+
rule word = l l l l l l l l
rule l = [a-z]`)
	const words = 600
	for _, b := range streamBackends {
		// The strict pass commits the first element and stores word at every word after it, in long,
		// which calls it twice there and which no "!" ends; the recovery pass ends each word with an
		// inserted ";".
		input := "abcdefgh; " + strings.Repeat("abcdefgh ", words)
		commit, resumed, spread, elements := 0, false, 0, 0
		o := engine.ParseOptions{Backend: b, MissingTokens: words + 1, Trace: func(e engine.TraceEvent) {
			if e.Rule != "item" {
				return // the check visits every entry
			}
			first, last, ok := strictEntries(e)
			if !ok {
				return
			}
			if !resumed {
				resumed = true
				if first < 10 {
					t.Errorf("%v: the recovery pass takes a strict entry at %d, before the commit point 10", b, first)
				}
			}
			spread = max(spread, last-first)
			if first <= commit-1024 {
				t.Errorf("%v: a strict entry at %d after the commit point %d", b, first, commit)
			}
		}}
		err := prog.ParseStreamWith("main", strings.NewReader(input), func(value.Node) error {
			// The element delivered ends at the commit point: the first after 10 units, each other 9.
			commit = 10 + 9*elements
			elements++
			return nil
		}, o)
		var errs value.SyntaxErrors
		if !errors.As(err, &errs) || elements != words+1 {
			t.Fatalf("%v: %d elements, error %v", b, elements, err)
		}
		if !resumed || spread < 2048 {
			t.Errorf("%v: the recovery pass reads strict entries over %d units, too few for the test", b, spread)
		}
	}
}

// TestStreamRecoveryDuplicateNotCounted checks that the recovered error that the parse leaves out as
// a duplicate of the strict error counts toward no diagnostic limit and reaches no callback: with
// the limit at the number of errors that remain, the stream keeps them all (no
// TruncatedSyntaxErrors), and the callback receives each of them once, while a driver that reports
// the duplicate (state.PassRecoveryDuplicates) is caught.
func TestStreamRecoveryDuplicateNotCounted(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(`@start
rule main = xs:item* #stream $$
rule item = ("b" ";") #recover(skip=[^;]* ";")`, "main")
	if err != nil {
		t.Fatal(err)
	}
	const input = "bz;b;"
	run := func(q *engine.Parser, limit int) (calls int, err error) {
		opts := append(recovering[:len(recovering):len(recovering)], engine.WithDiagnosticLimit(limit),
			engine.WithDiagnosticCallback(func(*value.SyntaxError) error { calls++; return nil }))
		return calls, q.ParseStream(&smallReads{s: input}, func(value.Node) error { return nil }, opts...)
	}
	for _, b := range streamBackends {
		q := p.OnBackend(b)
		var remain value.SyntaxErrors
		if _, err := q.Parse(input, recovering...); !errors.As(err, &remain) {
			t.Fatalf("%v: %v", b, err)
		}
		calls, err := run(q, len(remain))
		var truncated *value.TruncatedSyntaxErrors
		var got value.SyntaxErrors
		if errors.As(err, &truncated) || !errors.As(err, &got) || len(got) != len(remain) || calls != len(remain) {
			t.Errorf("%v: limit %d: %d callbacks, %v", b, len(remain), calls, err)
		}
		dup := q.WithTuning(state.Tuning{PassMut: state.PassRecoveryDuplicates})
		if calls, err := run(dup, len(remain)); !errors.As(err, &truncated) || calls != len(remain)+1 {
			t.Errorf("%v: the driver that reports the duplicate is not caught: %d callbacks, %v", b, calls, err)
		}
	}
}

// TestStreamRecoveryResumesOpenStarts checks that the recovery pass resumes in the start frame and in
// the capture and the @error label of the path that are open at the commit point, at the positions,
// with the lines and columns, where the strict pass entered them: the values begin where they began,
// and an insertion after the commit point takes the message of the label, at its line and column, which
// the strict pass's error does not, as the repetition in the label succeeds there. The
// resumed parse equals a recovery pass from the beginning of the input, which this input allows.
func TestStreamRecoveryResumesOpenStarts(t *testing.T) {
	t.Parallel()
	const grammar = `@start
rule main = h:"h" "\n" "(" w:((xs:item* #stream) @error("bad list")) ")" $$
rule item = [ab] ";" #missing "\n"`
	const input = "h\n(a;\nb\nb\n)"
	const strictErr = `3:2: syntax error: expected ";"`
	want := streamOutcome{err: strictErr + "\n3:2: bad list\n4:2: bad list"}
	p, err := compileTestSource(grammar, "main", enginetest.WithSourceInfo())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range streamBackends {
		q := p.OnBackend(b)
		strict := streamed(q, input, append(recovering[:len(recovering):len(recovering)], engine.WithoutRecovery())...)
		if len(strict.elems) != 1 || strict.err != strictErr {
			t.Fatalf("%v: the strict pass commits %v, not one element before its error", b, strict)
		}
		n, err := q.Parse(input, recovering...)
		if err == nil || !n.IsValid() {
			t.Fatalf("%v: the batch parse fails: %v", b, err)
		}
		var starts []int
		for _, e := range n.Field("w").Elems() {
			starts = append(starts, e.Start())
		}
		if n.Start() != 0 || n.Field("h").Start() != 0 || n.Field("w").Start() != 3 || fmt.Sprint(starts) != "[3 6 8]" {
			t.Errorf("%v: the value begins at %d, h at %d, w at %d and its elements at %v", b, n.Start(), n.Field("h").Start(), n.Field("w").Start(), starts)
		}
		got := batched(q, input, recovering...)
		if got.err != want.err || len(got.elems) != 3 {
			t.Errorf("%v: the batch parse is %v, want 3 elements and %q", b, got, want.err)
		}
		if s := streamed(q, input, recovering...); !s.equal(got) || s.err != want.err {
			t.Errorf("%v: the stream is %v, the batch parse %v", b, s, got)
		}
		restart := q.WithTuning(state.Tuning{PassMut: state.PassNoCheckpoints})
		m, _ := restart.Parse(input, recovering...)
		if nodeJSON(m) != nodeJSON(n) || batched(restart, input, recovering...).err != got.err {
			t.Errorf("%v: the resumed parse differs from a pass from the beginning: %s, %s", b, nodeJSON(n), nodeJSON(m))
		}
	}
}

// TestStreamRecoveryRecursiveStartDiagnostics checks the diagnostics of the recovery pass of a stream
// whose start rule a nested call reaches, so that its top call is memoized and takes a mark of the
// recovered errors: the commits settle the errors before them, and the strict pass's error, which
// the stream delivers first, is no entry of that record. The callback and the tail receive the
// strict error first, then the errors that the batch parse reports after it.
func TestStreamRecoveryRecursiveStartDiagnostics(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(`@start
rule main = stmt* #stream fin
rule stmt = "(" main ")" / ([a-z]+ "=" [0-9]+ ";") #recover(skip=[^;!()]* ";")
rule fin = "!" #recover(skip=[^!()]* "!") / ""`, "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"(a=1;b;)", "a;(b;(c=1;d;)e;)f;"} {
		for _, b := range streamBackends {
			q := p.OnBackend(b)
			var want value.SyntaxErrors
			if _, err := q.Parse(input, recovering...); !errors.As(err, &want) {
				t.Fatalf("%v %q: %v", b, input, err)
			}
			var got []string
			opts := append(recovering[:len(recovering):len(recovering)], engine.WithDiagnosticLimit(len(want)),
				engine.WithDiagnosticCallback(func(e *value.SyntaxError) error { got = append(got, e.Error()); return nil }))
			err := q.ParseStream(&smallReads{s: input}, func(value.Node) error { return nil }, opts...)
			if err == nil || err.Error() != want.Error() || strings.Join(got, "\n") != want.Error() {
				t.Errorf("%v %q: callbacks %q, error %v, want %v", b, input, got, err, want)
			}
		}
	}
}

// TestStreamRecoveryTuples checks the elements of a #stream repetition whose element is a choice with a
// sequence: an iteration gives the tuple of the sequence that matched, and a tuple of one element
// around any other value (spec/language/parser-expressions.md, Capture). The recovery pass takes the
// elements before the last commit point from the checkpoint and matches the others itself, so both
// passes must give the same form, in a stream and in the list of a batch parse.
func TestStreamRecoveryTuples(t *testing.T) {
	t.Parallel()
	// An element is written as its String method writes it, or, where size is set, has that many
	// elements, of which the only one of an element of size 1 is an error.
	type element struct {
		text string
		size int
	}
	pair := func(l, r string) element { return element{text: fmt.Sprintf(`(l:%q@w "-" r:%q@w ";")`, l, r)} }
	for _, c := range []struct {
		name, src, input string
		want             []element
	}{
		{"skip", `@start
rule main = h:"h" xs:((l:w "-" r:w ";" / w) #recover(skip=[^;]* ";"))* #stream $$
rule w = [0-9]`, "h1-2;3x;4-5;6", []element{pair("1", "2"), {text: `("3"@w)`}, {size: 1}, pair("4", "5"), {text: `("6"@w)`}}},
		{"insertion", `@start
rule main = h:"h" xs:(l:w "-" r:w ";" #missing / x:w ",")* #stream $$
rule w = [0-9]`, "h1-2;3,4-55,6-7;", []element{pair("1", "2"), {text: `(x:"3"@w ",")`}, {size: 4}, {text: `(x:"5"@w ",")`}, pair("6", "7")}},
	} {
		compiled, err := compileTestSource(c.src, "main", enginetest.WithSourceInfo())
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range streamBackends {
			p := compiled.OnBackend(b)
			check := func(form string, got []value.Node, err error) {
				t.Helper()
				if !isSyntaxErrors(err) {
					t.Errorf("%s, %v, %s: %v, want the errors of a recovered parse", c.name, b, form, err)
				}
				if len(got) != len(c.want) {
					t.Errorf("%s, %v, %s: %d elements, want %d", c.name, b, form, len(got), len(c.want))
					return
				}
				for i, w := range c.want {
					n := got[i]
					if w.size == 0 && n.String() != w.text {
						t.Errorf("%s, %v, %s: element %d is %s, want %s", c.name, b, form, i, n, w.text)
					}
					if w.size != 0 && (n.Kind() != value.KindTuple || n.Len() != w.size || w.size == 1 && n.Elem(0).Kind() != value.KindError) {
						t.Errorf("%s, %v, %s: element %d is %s, want a tuple of %d", c.name, b, form, i, n, w.size)
					}
				}
			}
			var elems []value.Node
			err := p.ParseStream(&smallReads{s: c.input}, func(n value.Node) error {
				elems = append(elems, n)
				return nil
			}, recovering...)
			check("stream", elems, err)
			n, err := p.Parse(c.input, recovering...)
			if !n.IsValid() {
				t.Errorf("%s, %v: %v, want a recovered value", c.name, b, err)
				continue
			}
			elems = nil
			for i, xs := 0, n.Field("xs"); i < xs.Len(); i++ {
				elems = append(elems, xs.Elem(i))
			}
			check("batch", elems, err)
		}
	}
}
