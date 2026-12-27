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
	"syntaxir.dev/sxir/pkg/runtime"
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
// delivers, and the error of the parse. The elements of a repetition without a capture are the
// children of the value before the end of input.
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
	if w := n.Field("w"); w.IsValid() {
		list = w.Field("xs")
	}
	if !list.IsValid() {
		list = n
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
// that the strict pass stored for a pass-independent rule at or after the commit point: it returns
// what a pass with a memo of its own returns (state.PassStreamFreshMemo) and counts fewer units.
func TestStreamRecoverySharesStrictMemo(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(`@start
rule main = xs:item* #stream $$
rule item = w:word ";" / w:word "!" #missing
rule word = [a-z]+`, "main")
	if err != nil {
		t.Fatal(err)
	}
	const input = "ab;cdefghij"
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
// and an insertion after the commit point takes the message of the label, at its line and column. The
// resumed parse equals a recovery pass from the beginning of the input, which this input allows.
func TestStreamRecoveryResumesOpenStarts(t *testing.T) {
	t.Parallel()
	const grammar = `@start
rule main = h:"h" "\n" "(" w:((xs:item* #stream) @error("bad list")) ")" $$
rule item = [ab] ";" #missing "\n"`
	const input = "h\n(a;\nb\nb\n)"
	want := streamOutcome{err: "3:2: bad list; 4:2: bad list"}
	p, err := compileTestSource(grammar, "main", enginetest.WithSourceInfo())
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range streamBackends {
		q := p.OnBackend(b)
		strict := streamed(q, input, append(recovering[:len(recovering):len(recovering)], engine.WithoutRecovery())...)
		if len(strict.elems) != 1 || strict.err != "3:2: bad list" {
			t.Fatalf("%v: the strict pass commits %v, not one element before its error", b, strict)
		}
		n, err := q.Parse(input, recovering...)
		if err == nil || !n.IsValid() {
			t.Fatalf("%v: the batch parse fails: %v", b, err)
		}
		var starts []int
		for _, e := range n.Field("w").Field("xs").Elems() {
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

// memoryStopped reports whether the batch parse of input on p with recovery enabled under the memory
// limit stops at the limit.
func memoryStopped(t *testing.T, p *engine.Parser, input string, limit uint64) bool {
	t.Helper()
	_, err := p.Parse(input, append(recovering[:len(recovering):len(recovering)], engine.WithLimits(runtime.Limits{Memory: limit}))...)
	var le *runtime.LimitError
	return errors.As(err, &le) && le.Kind == runtime.LimitMemory
}

// leastMemory returns the least memory limit under which the batch parse of input on p does not
// stop at the limit.
func leastMemory(t *testing.T, p *engine.Parser, input string) uint64 {
	t.Helper()
	lo, hi := uint64(1), uint64(1)<<30
	if memoryStopped(t, p, input, hi) {
		t.Fatalf("%q stops under %d bytes", input, hi)
	}
	for lo < hi {
		mid := lo + (hi-lo)/2
		if memoryStopped(t, p, input, mid) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

// TestStreamRecoveryCountsCheckpoint checks that the memory that the checkpoint of a resuming
// recovery pass keeps of its strict pass, the elements of the batch value before the commit point
// among them, stays counted until the parse ends: a memory limit between the least that the parse
// needs and the least that it would need without the checkpoint counted stops the parse.
func TestStreamRecoveryCountsCheckpoint(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(streamCases[0].grammar, streamCases[0].start, enginetest.WithSourceInfo())
	if err != nil {
		t.Fatal(err)
	}
	input := strings.Repeat("ax", 200) + "b"
	for _, b := range streamBackends {
		q := p.OnBackend(b)
		counted := leastMemory(t, q, input)
		uncounted := leastMemory(t, q.WithTuning(state.Tuning{PassMut: state.PassUncountedCheckpoint}), input)
		if uncounted >= counted {
			t.Errorf("%v: the parse needs %d bytes, and %d without the checkpoint counted", b, counted, uncounted)
			continue
		}
		if !memoryStopped(t, q, input, uncounted) {
			t.Errorf("%v: the parse does not stop under %d bytes, the least without the checkpoint counted", b, uncounted)
		}
	}
}
