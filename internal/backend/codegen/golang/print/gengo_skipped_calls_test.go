package print_test

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

// A guard that skips an alternative stores the failures that the calls it skips would store, and a later
// call that one of them answers reports the examined end stored with it. The tests here check that end
// where it is known, and that the calls of a parser are those of one without guards.

// skippedCallCases are the cases of codegentest.SkippedCalls, one input each.
func skippedCallCases() (calls []codegentest.SkippedCall, cases []codegentest.Case) {
	calls = codegentest.SkippedCalls()
	for _, c := range calls {
		cases = append(cases, codegentest.Case{Name: c.Name, Src: c.Src, Inputs: []string{c.Input}})
	}
	return calls, cases
}

// checkSkippedCall checks that every call of the rule of c at its position, on the route that where
// names, has the examined end of c, and that the memo answers one if skips is set, for a parser whose
// guards skip the calls before it.
func checkSkippedCall(t *testing.T, c codegentest.SkippedCall, events []instrument.TraceEvent, where string, skips bool) {
	t.Helper()
	skipped, hits := 0, 0
	for _, e := range events {
		if e.Rule == c.Rule && e.Pos == c.Pos && e.Kind == instrument.TraceExit {
			if e.Memo {
				hits++
			}
			if e.Matched || e.Examined != c.Examined {
				t.Errorf("%s, %s: %s@%d matched %v, examined %d (memo %v); want a failure that examined %d", c.Name, where, e.Rule, e.Pos, e.Matched, e.Examined, e.Memo, c.Examined)
			}
		}
		if e.Kind == instrument.TraceSkipped && e.Pos == c.Pos {
			skipped++
		}
	}
	if hits == 0 {
		t.Errorf("%s, %s: the memo answers no call of %s@%d", c.Name, where, c.Rule, c.Pos)
	}
	if skips && skipped == 0 {
		t.Errorf("%s, %s: no guard skips a call at %d", c.Name, where, c.Pos)
	}
}

// checkSkippedReports checks the reports of generated parsers on skippedCallCases in the unit of each
// case, and that they cover the entries.
func checkSkippedReports(t *testing.T, calls []codegentest.SkippedCall, reports []agreeReport) {
	t.Helper()
	seen := map[string]int{}
	for _, r := range reports {
		// A Document parse takes no guard that passes a memoized call.
		if c := calls[r.Case]; r.Bytes == c.Bytes && r.Entry != "document" && r.Entry != "edit" {
			seen[r.Entry]++
			checkSkippedCall(t, c, r.Events, r.Entry, true)
		}
	}
	for _, entry := range []string{"parse", "recognize", "stream", "value"} {
		if seen[entry] != len(calls) {
			t.Errorf("%d reports of %s, want %d", seen[entry], entry, len(calls))
		}
	}
}

// TestSkippedCallExaminedEnds checks codegentest.SkippedCalls on every route of the generated Go parsers.
func TestSkippedCallExaminedEnds(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated consumers")
	}
	codegentest.EachMode(t, func(t *testing.T) {
		calls, cases := skippedCallCases()
		checkSkippedReports(t, calls, runAgreeProbesWith(t, cases, true))
	})
}

// TestTSSkippedCallExaminedEnds checks codegentest.SkippedCalls on every route of the generated
// TypeScript parsers.
func TestTSSkippedCallExaminedEnds(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript consumers")
	}
	node := tooltest.RequireNode(t)
	codegentest.EachMode(t, func(t *testing.T) {
		calls, cases := skippedCallCases()
		checkSkippedReports(t, calls, runTSAgreeProbesWith(t, node, cases, true))
	})
}

// TestEngineSkippedCallExaminedEnds checks codegentest.SkippedCalls on every engine backend, which skips
// no call of a memoized rule.
func TestEngineSkippedCallExaminedEnds(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.SkippedCalls() {
		prog := mustCompile(t, c.Src)
		for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
			for _, entry := range []string{"parse", "recognize", "stream"} {
				events, _, _ := engineObservation(t, prog, agreeReport{Entry: entry, Bytes: c.Bytes}, c.Input, b, nil, 0)
				checkSkippedCall(t, c, events, fmt.Sprintf("%v %s", b, entry), false)
			}
		}
	}
}

// guardCounts are the numbers of events compared, and of the calls that guards skip that pair with a call
// of the parser without guards or with none.
type guardCounts struct{ compared, paired, unpaired int }

// guardMismatches compares the reports of the parsers without guards with those of the parsers with
// them, call by call (callsAgree) and profile by profile (profilesAgree), and returns the differences,
// the number of events compared, and the numbers of the calls that the guards skip and of those of them
// that pair with a call of the parser without guards, by entry.
func guardMismatches(t *testing.T, cases []codegentest.Case, without, with []agreeReport) (diffs map[string][]string, counts map[string]guardCounts) {
	t.Helper()
	if len(without) != len(with) {
		t.Fatalf("%d reports without guards, %d with them", len(without), len(with))
	}
	diffs, counts = map[string][]string{}, map[string]guardCounts{}
	for i, a := range without {
		b := with[i]
		if a.Case != b.Case || a.Input != b.Input || a.Bytes != b.Bytes || a.Entry != b.Entry {
			t.Fatalf("report %d is of another parse without guards than with them", i)
		}
		in := cases[a.Case].Inputs[a.Input]
		unit := input.CodePoints
		if a.Bytes {
			unit = input.Bytes
		}
		aside, msg := callsAgree(a.Events, b.Events, in, unit)
		if msg == "" {
			msg = profilesAgree(a.Profile, b.Profile, aside)
		}
		if msg == "" && a.Err != b.Err {
			msg = fmt.Sprintf("error %s, %s", a.Err, b.Err)
		}
		if msg != "" {
			diffs[a.Entry] = append(diffs[a.Entry], fmt.Sprintf("%s %q bytes=%v %s: %s", cases[a.Case].Name, in, a.Bytes, a.Entry, msg))
		}
		n := counts[a.Entry]
		n.compared += aside.compared
		n.paired += aside.paired
		n.unpaired += aside.unpaired
		counts[a.Entry] = n
	}
	return diffs, counts
}

// reportGuardMismatches reports the differences, and an entry whose parses did not show what the
// comparison is about: every entry compares events, and every entry but those of a Document has skipped
// calls that pair with calls of the parser without guards.
func reportGuardMismatches(t *testing.T, diffs map[string][]string, counts map[string]guardCounts) {
	t.Helper()
	t.Logf("counts by entry: %+v", counts)
	for _, entry := range []string{"parse", "recognize", "value", "stream", "document", "edit"} {
		n := counts[entry]
		if n.compared == 0 {
			t.Errorf("no event of %s compared", entry)
		}
		// A Document parse takes no guard that passes a memoized call.
		if document := entry == "document" || entry == "edit"; !document && n.paired == 0 {
			t.Errorf("no skipped call of %s compared", entry)
		}
		for i, msg := range diffs[entry] {
			if i == 10 {
				t.Errorf("%d more differences of %s", len(diffs[entry])-i, entry)
				break
			}
			t.Error(msg)
		}
	}
}

// TestGuardsKeepObservedCalls checks that the observed parses of the generated Go parsers report the
// calls, profiles and errors of parsers generated without guards, on examinedCases and every route,
// but for the calls that guards skip.
func TestGuardsKeepObservedCalls(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated consumers")
	}
	codegentest.EachMode(t, func(t *testing.T) {
		cases := examinedCases(t)
		without := runAgreeProbesWith(t, cases, true, "guards")
		diffs, counts := guardMismatches(t, cases, without, runAgreeProbesWith(t, cases, true))
		reportGuardMismatches(t, diffs, counts)
	})
}

// TestTSGuardsKeepObservedCalls is TestGuardsKeepObservedCalls for the generated TypeScript parsers.
func TestTSGuardsKeepObservedCalls(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript consumers")
	}
	node := tooltest.RequireNode(t)
	codegentest.EachMode(t, func(t *testing.T) {
		cases := examinedCases(t)
		without := runTSAgreeProbesWith(t, node, cases, true, "guards")
		diffs, counts := guardMismatches(t, cases, without, runTSAgreeProbesWith(t, node, cases, true))
		reportGuardMismatches(t, diffs, counts)
	})
}
