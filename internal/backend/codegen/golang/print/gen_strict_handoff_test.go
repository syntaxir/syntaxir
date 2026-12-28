package print_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// The tests of the entries that the strict pass of a generated Go batch or stream parse hands to its
// recovery pass (spec/runtime/parsing.md#strict-first-recovery): the recovery pass reads the strict
// memo's entries of the pass-independent rules, as the engine's does, and their memory stays counted,
// with the storage of the strict pass's values counted once when a checkpoint keeps it as well.

// handoffGrammar has a statement rule that recovers, whose alternatives both call lhs, an adoptable
// rule (spec/runtime/parsing.md#pass-independent-rules): the strict pass stores its entries at every
// statement that takes the second alternative, which the recovery pass adopts in place of the calls
// of letter. A lookahead calls each statement first, so that the strict pass also stores the entries of
// stmt, which is pass-dependent: the recovery pass must not read them.
const handoffGrammar = `@start
rule main = (&stmt stmt)* $$
rule stmt = (lhs "=" [a-z] ";" / lhs "(" ")" ";") #recover(skip=[^;]* ";")
rule lhs = letter "." letter
rule letter = [a-z]
`

// handoffNames are the rules of statements whose lhs is pass-independent but not adoptable, as it repeats
// a call and its names repeat a character: the recovery pass evaluates each of its calls.
const handoffNames = `rule lhs = name ("." name)*
rule name = [a-z]+
`

// handoffCases are the comparisons of the hand-off: statements before an error that #recover
// skips, before one that nothing recovers, and without an error, for an adoptable lhs and for one that
// is not (handoffNames).
func handoffCases() []passCase {
	calls := strings.Repeat("a.b();", 20)
	names := strings.Repeat("a.b.c();", 20)
	return []passCase{
		{"statements", handoffGrammar, "main", []string{calls + "a.b=;" + calls, calls + "a.b=c", calls}, passModes},
		{"not adoptable", `@start
rule main = (&stmt stmt)* $$
rule stmt = (lhs "=" name ";" / lhs "(" ")" ";") #recover(skip=[^;]* ";")
` + handoffNames, "main", []string{names + "a.b = ;" + names, names + "a.b = c", names}, passModes},
	}
}

// handoffMutants are the mutants of the hand-off that the comparison with the engine must catch: the
// recovery pass starts with a fresh memo, as it did before the hand-off, which spends more units, and
// the strict pass hands it the entries of every rule, which the recovery pass reads, pass-dependent
// ones included: a statement that failed in the strict pass fails again where #recover recovers it.
var handoffMutants = []struct {
	name    string
	replace map[string][2]string
}{
	{"fresh memo", map[string][2]string{"recovery_passes.go": {"\tq.strictMemo, q.strictBase = t, base+from\n", "\tq.strictBase = base + from\n"}}},
	{"typed fresh memo", map[string][2]string{"recovery_passes.go": {"\tq.strictTyped = &typedDocumentState{slots: slots}\n", "\n"}}},
	{"dependent entries", map[string][2]string{"budget.go": {
		"\treturn r.strictId >= 0 && (inserting && r.adoptableIns || !inserting && r.adoptable)\n",
		"\treturn r.strictId >= 0\n",
	}}},
}

// libWith returns a copy of the library with the replacements of a mutant, by file.
func libWith(t *testing.T, name string, replace map[string][2]string) string {
	t.Helper()
	return codegentest.LibCopyWith(t, func(file, src string) string {
		r, ok := replace[file]
		if !ok {
			return src
		}
		if !strings.Contains(src, r[0]) {
			t.Fatalf("%s: %s does not contain %q", name, file, r[0])
		}
		return strings.Replace(src, r[0], r[1], 1)
	}, nil)
}

// TestGeneratedStrictHandoff checks that the recovery pass of a generated batch parse reads the
// entries that its strict pass handed to it as the engine's recovery pass does, in every entry point:
// the outcomes and the units equal the engine's, whose tests check that the hand-off spends fewer
// units than a fresh memo and changes no outcome. With each mutant of the hand-off, some line must
// differ.
func TestGeneratedStrictHandoff(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	for _, m := range generatedPassMismatches(t, goBin, codegentest.LibCopy(), handoffCases()) {
		t.Error(m)
	}
	for _, mut := range handoffMutants {
		if len(generatedPassMismatches(t, goBin, libWith(t, mut.name, mut.replace), handoffCases())) == 0 {
			t.Errorf("mutant %q not caught", mut.name)
		}
	}
}

// handoffStreamCases are the stream comparisons of the hand-off: the statements of handoffCases,
// which the stream repeats, before an error that #recover skips, before one that nothing recovers,
// and without an error. The recovery pass resumes at the last commit point, before the statement in
// error, whose lhs the strict pass stored, past the floor of its memo, which a stream prunes once a
// window of 1024 units was committed: 200 statements take it past 0.
func handoffStreamCases() []codegentest.Case {
	calls := strings.Repeat("a.b();", 200)
	names := strings.Repeat("a.b.c();", 200)
	return []codegentest.Case{{Name: "statements", Src: `rule main = (lhs "=" [a-z] ";" / lhs "(" ")" ";") #recover(skip=[^;]* ";")
rule lhs = letter "." letter
rule letter = [a-z]
`, Inputs: []string{calls + "a.b=;" + calls, calls + "a.b=c", calls}},
		{Name: "not adoptable", Src: `rule main = (lhs "=" name ";" / lhs "(" ")" ";") #recover(skip=[^;]* ";")
` + handoffNames, Inputs: []string{names + "a.b = ;" + names, names + "a.b = c", names}}}
}

// TestGeneratedStreamStrictHandoff checks that the recovery pass of a generated stream parse reads
// the entries that its strict pass kept at or after the floor of its memo as the engine's does: the
// elements, the error and the units equal the engine's, in both units, at several missing-token
// limits, observed and not. With a library whose stream starts its recovery pass with a fresh memo,
// or reads the strict memo from the start of the input rather than from its floor, some parse must
// differ.
func TestGeneratedStreamStrictHandoff(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	cases := handoffStreamCases()
	for _, m := range generatedStreamInsertionMismatches(t, goBin, codegentest.LibCopy(), cases) {
		t.Error(m)
	}
	mutants := []struct {
		name    string
		replace map[string][2]string
	}{
		{"stream fresh memo", map[string][2]string{"stream.go": {"\tp.handStrictEntries(q, r.forPass(o, passRecovery), o)\n", "\n"}}},
		{"stream floor ignored", map[string][2]string{"budget.go": {"\tif pos -= p.strictBase; pos < 0 {\n", "\tif pos < 0 {\n"}}},
	}
	for _, mut := range mutants {
		if len(generatedStreamInsertionMismatches(t, goBin, libWith(t, mut.name, mut.replace), cases)) == 0 {
			t.Errorf("mutant %q not caught", mut.name)
		}
	}
}

// handoffMemoryGrammar has a start rule with a #stream repetition whose elements call word, a
// pass-independent rule that the parse memoizes, in two alternatives: a batch parse of
// handoffMemoryInput hands the recovery pass the entries of word, which hold values, and resumes it
// from the checkpoint after 200 elements, which holds values too. Both keep the storage of the strict
// pass's values. The value of word is its own: a call inside an #atomic expression builds none, so
// its entries would hold no value.
const handoffMemoryGrammar = `type Top = { Items []Item }
type Item = { Name node[string] }

@start
rule main Top = xs:item* #stream $$ => Top{Items: $xs.Value}
rule item Item = (w:word ";" #missing => Item{Name: $w}) / (w:word "x" => Item{Name: $w}) / (w:"b" ";" #missing => Item{Name: $w})
rule word = (name ("." name)*) #atomic
rule name = [a-w]+
`

// handoffMemoryInput is an input whose recovery pass resumes after 200 elements, in which the strict
// pass stored an entry of word.
var handoffMemoryInput = strings.Repeat("ax", 200) + "b"

// TestGeneratedHandoffCountedOnce checks that a generated batch parse whose strict pass hands entries
// with values to a recovery pass that resumes from a checkpoint with values counts the storage of the
// strict pass's values exactly once, in its Parse and its ParseValue: it needs less memory than with
// a library that counts the storage for both, and under the least memory limit of a library that
// counts it for neither, the parse stops at the limit.
func TestGeneratedHandoffCountedOnce(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	twice := libWith(t, "counted twice", map[string][2]string{
		"stream_checkpoint.go": {"\tif ck.holdsValues() && !c.sharedValues {\n", "\tif ck.holdsValues() {\n"},
	})
	never := libWith(t, "counted never", map[string][2]string{
		"stream_checkpoint.go": {"\tif ck.holdsValues() && !c.sharedValues {\n", "\tif false {\n"},
		"recovery_passes.go":   {"\tif values && !c.sharedValues {\n", "\tif false {\n"},
	})
	m2 := generatedCheckpointMemory(t, goBin, twice, handoffMemoryGrammar, handoffMemoryInput, 0, 0)
	m0 := generatedCheckpointMemory(t, goBin, never, handoffMemoryGrammar, handoffMemoryInput, 0, 0)
	got := generatedCheckpointMemory(t, goBin, codegentest.LibCopy(), handoffMemoryGrammar, handoffMemoryInput, m0.Least, m0.TypedLeast)
	if got.Least >= m2.Least || got.Least <= m0.Least || !got.Stopped {
		t.Errorf("Parse needs %d bytes, %d counting the values twice and %d never; stopped under %d: %t", got.Least, m2.Least, m0.Least, m0.Least, got.Stopped)
	}
	if got.TypedLeast >= m2.TypedLeast || got.TypedLeast <= m0.TypedLeast || !got.TypedStopped {
		t.Errorf("ParseValue needs %d bytes, %d counting the values twice and %d never; stopped under %d: %t", got.TypedLeast, m2.TypedLeast, m0.TypedLeast, m0.TypedLeast, got.TypedStopped)
	}
}
