package print_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// The results of the strict pass that the recovery pass of a batch parse or a stream takes in the
// generated TypeScript parsers (spec/runtime/parsing.md#pass-independent-rules): the results, the errors
// and the compute units are the engine's. The units tell which calls a pass evaluates.

// lookaheadStateGrammar has the rule k, called outside a lookahead by a and inside and outside one by
// the skip of item. A recovery pass that takes the strict result of a, which hides that call of k,
// evaluates k twice, and one that evaluates a once.
const lookaheadStateGrammar = `rule main = (pre / item)* $$
rule pre  = "@" #recover(skip=&k k ";")
rule item = stmt #recover(skip="+" &k k [^;]* ";")
rule stmt = a "!" ";" / a "?" ";" / w ";"
rule a    = ("+" k / "-") => 1
rule k    = w "_"?
rule w    = [a-z]+
`

// lookaheadEntryGrammar has the adoptable rule k, which the strict pass calls at an item in lookaheads
// alone, and the recovery pass first outside one, in the skip of pre: the entry of the lookaheads, which
// has no expectations, does not answer that call.
const lookaheadEntryGrammar = `rule main = item* $$
rule item = pre / &(k "!") [a-z] "x" / &(k "?") [a-z] "y" / &(k ",") [a-z] "z"
rule pre = "@" #recover(skip=k ";")
rule k = l [0-9]
rule l = [a-z]
`

// scanHeatRules are statements whose names walk w. A recovery pass that takes the strict result of a
// name leaves out a walk, which decides whether the pass records the later ones.
const scanHeatRules = `rule stmt = call / assign / lone
rule call = name "(" expr ")" ";"
rule assign = name "=" expr ";"
rule lone = w "?" ";"
rule name = w "_"?
rule w = [a-z]+
rule expr = term ("+" term)*
rule term = name / [0-9]+
`

const scanHeatGrammar = `rule main = (item "!" / item)* $$
rule item = stmt #recover(skip=[^;]* ";")
` + scanHeatRules

const scanHeatStreamGrammar = `@start
rule main = block* #stream $$
rule block = "{" item* "}"
rule item = stmt #recover(skip=[^;]* ";")
` + scanHeatRules

// adoptableRules have the adoptable rules kw and num: they are memoized and their evaluations call no
// memoized rule and repeat nothing.
const adoptableRules = `rule item = (kw "1" / kw "2" / num ":" / &num num "," / name) ";"
rule kw = "if" !idc
rule num = [0-9] idc?
rule idc = [a-z]
rule name = [a-z]+
`

const adoptableGrammar = `rule main = (item #recover(skip=[^;]* ";"))* $$
` + adoptableRules

// adoptableInsertGrammar inserts, so that a pass with insertion adopts too, name included.
const adoptableInsertGrammar = `rule main = (item #recover(skip=[^;]* ";") / gap)* $$
rule gap = "<" name "=" #missing name ">" #missing
` + adoptableRules

const adoptableStreamGrammar = `@start
rule main = block* #stream $$
rule block = "{" (item #recover(skip=[^;}]* ";"))* "}"
` + adoptableRules

// adoptableCycleGrammar has a left recursion, under which a pass evaluates a deferred call of an
// adoptable rule that makes a value.
const adoptableCycleGrammar = `rule main = (sum #recover(skip=[^;]* ";"))* $$
rule sum = add ";" / add "." ";"
rule add = add "+" num / add "-" num / num "!" / num
rule num = [0-9] idc?
rule idc = [a-z]
`

// manyStrictEntries is the number of the adoptable rules of manyEntriesGrammar, more than the entries
// that a lookup compares without an index.
const manyStrictEntries = 40

// manyEntriesItem has manyStrictEntries adoptable rules that are called twice at a position each, so that
// the strict memo holds an entry of each there. Every call matches and the strict pass fails after it.
func manyEntriesItem() string {
	var item, rules strings.Builder
	for i := range manyStrictEntries {
		fmt.Fprintf(&item, " / r%[1]d \"!%[1]d.\" / r%[1]d \"?%[1]d.\"", i)
		fmt.Fprintf(&rules, "rule r%d = \"x\" !idc\n", i)
	}
	return "rule item = (" + item.String()[3:] + ") \";\"\nrule idc = [a-z]\n" + rules.String()
}

// strictAdoptionCases are the cases of the batch parses.
func strictAdoptionCases() []codegentest.Case {
	return []codegentest.Case{
		{Name: "lookahead state", Src: lookaheadStateGrammar, Inputs: []string{"zz;-?;+abcdefgh%;", "zz;-?;+" + strings.Repeat("a", 60) + "%;+b!;"}},
		{Name: "entry of a lookahead", Src: lookaheadEntryGrammar, Inputs: []string{"a1;b2;c3;1;", "a1;b2;"}},
		{Name: "scan heat", Src: scanHeatGrammar, Inputs: []string{strings.Repeat("a", 24) + "=1;x=;" + strings.Repeat("b", 1000) + "?;", "a=1;x=;" + strings.Repeat("b", 1000) + "?;"}},
		{Name: "adoptable", Src: adoptableGrammar, Inputs: []string{"if1;if2;3a,;4:;%;if1;", "if2;5b%;if1;6,;", "%;ab;iff;7c,;", "if1;2"}},
		{Name: "adoptable with insertion", Src: adoptableInsertGrammar, Inputs: []string{"if2;3a,;<ab=cd>if1;", "if2;3a,;<ab cd;if2;", "3a,;<abcd<e=f>%;if1;4b:;"}},
		{Name: "adoptable with left recursion", Src: adoptableCycleGrammar, Inputs: []string{"1+2a-3.;4!+5;+;1+2;", "1a.;2b+;3c-4d.;"}},
		{Name: "many entries", Src: "rule main = (item #recover(skip=[^;]* \";\"))* $$\n" + manyEntriesItem(), Inputs: []string{"x?39.;x!0.;x;", "x%;x?39.;"}},
	}
}

// strictStreamCase is a grammar whose start rule main has a #stream repetition, with inputs.
type strictStreamCase struct {
	name, src string
	inputs    []string
}

// strictAdoptionStreams returns the cases of the streams.
func strictAdoptionStreams() []strictStreamCase {
	return []strictStreamCase{
		{"scan heat", scanHeatStreamGrammar, []string{"{" + strings.Repeat("a", 24) + "?;x=;" + strings.Repeat("b", 1000) + "?;}"}},
		{"adoptable", adoptableStreamGrammar, []string{"{if1;}{if2;3a,;%;4:;}{if1;}", "{if2;5b,;}{6,;if2;7", "{%;if2;}{3a,;x%;}"}},
		{"many entries", "@start\nrule main = block* #stream $$\nrule block = \"{\" (item #recover(skip=[^;}]* \";\"))* \"}\"\n" + manyEntriesItem(), []string{"{x?39.;x!0.;x;x?38.;}"}},
	}
}

// adoptionRule matches the constant of a rule in the tables of the strict pass (K, L) and of the
// recovery pass without insertion (R, Q): the name, whether the rule makes no value, and the ID.
var adoptionRule = regexp.MustCompile(`(?m)^const ([RQKL])(\d+) = mkRule\(\d+, ("[^"]+"), .*, (true|false), \[[^\]]*\]\);$`)

// adoptEveryRule is the mutant that takes the strict result of every pass-independent rule in a pass
// without insertion, whatever its evaluation leaves behind.
func adoptEveryRule(src string) string {
	ids := map[string]string{}
	var rules [][]string
	for _, m := range adoptionRule.FindAllStringSubmatch(src, -1) {
		if m[1] == "K" || m[1] == "L" {
			ids[m[1]+m[3]+m[4]] = m[2]
		} else {
			rules = append(rules, m)
		}
	}
	var out strings.Builder
	for _, table := range [][2]string{{"R", "K"}, {"Q", "L"}} {
		var adopts, entries []string
		for _, m := range rules {
			if m[1] != table[0] {
				continue
			}
			v := m[1] + m[2]
			entries = append(entries, v)
			if strings.Contains(src, "\n"+v+".recovers = true;") {
				continue
			}
			id, ok := ids[table[1]+m[3]+m[4]]
			if !ok {
				id = m[2] // the strict pass runs the same table
			}
			fmt.Fprintf(&out, "%[1]s.strictId = %[2]s;\n%[1]s.adoptable = true;\n%[1]s.answersDeferred = true;\n", v, id)
			adopts = append(adopts, id)
		}
		for _, v := range entries {
			fmt.Fprintf(&out, "%s.adopts = [%s];\n", v, strings.Join(adopts, ", "))
		}
	}
	if out.Len() == 0 {
		return src // a file without rules
	}
	return src + "\n" + out.String()
}

// replaceOnce returns the mutant that replaces from with to.
func replaceOnce(from, to string) func(string) string {
	return func(src string) string { return strings.Replace(src, from, to, 1) }
}

const (
	adoptGuard  = "if (!r.adoptable) return null;"
	answerGuard = "if (this.strictMemo === null || !r.answersDeferred) return null;"
)

// strictAdoptionMutants are changes of the adoption, each with the case that catches it and whether
// that is one of strictAdoptionStreams.
var strictAdoptionMutants = []struct {
	name, on string
	stream   bool
	mutate   func(string) string
}{
	{"every rule, lookahead state", "lookahead state", false, adoptEveryRule},
	{"every rule, scan heat", "scan heat", false, adoptEveryRule},
	{"every rule, stream", "scan heat", true, adoptEveryRule},
	{"no adoption", "adoptable", false, replaceOnce(adoptGuard, "if (r.id >= 0) return null;")},
	{"no adoption, stream", "adoptable", true, replaceOnce(adoptGuard, "if (r.id >= 0) return null;")},
	{"deferred calls evaluated", "adoptable", false, replaceOnce(answerGuard, "if (this.strictMemo !== null || !r.answersDeferred) return null;")},
	{"deferred calls answered under a left recursion", "adoptable with left recursion", false, func(src string) string {
		// The caller tests the fact before it asks for the answer.
		return strings.ReplaceAll(src, "answersDeferred", "adoptable")
	}},
	{"the entry of a lookahead", "entry of a lookahead", false, replaceOnce("    return e !== null && (!e.silent || this.silent > 0) ? e : null;\n", "    return e;\n")},
	{"at most memoScan entries", "many entries", false, replaceOnce("e = this.memoProbe(this.strictIndexAt(m, pos), memoKeyHash(rule, min, env), match);", "e = null;")},
}

// TestGeneratedTSStrictAdoption checks that a batch parse, a recognition and a typed parse, with and
// without a limit of missing tokens and in parsers with a Document or observability too, take the strict
// results that the engine takes: the results and the compute units are the engine's.
func TestGeneratedTSStrictAdoption(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	node := tooltest.RequireNode(t)
	for _, missing := range []int{0, 8} {
		for _, opts := range []common.GenOptions{{Expectations: true}, {Expectations: true, Observable: true}, {Expectations: true, Document: true}} {
			for _, m := range codegentest.TSParsersRecoveryMismatches(t, node, recoveryCasesFor(strictAdoptionCases(), missing), opts, missing, false, nil) {
				t.Errorf("limit %d, observable %v, Document %v: %s", missing, opts.Observable, opts.Document, m)
			}
		}
	}
}

// TestGeneratedTSStrictAdoptionStreams is TestGeneratedTSStrictAdoption for streams, in every chunking.
func TestGeneratedTSStrictAdoptionStreams(t *testing.T) {
	t.Parallel()
	for _, c := range strictAdoptionStreams() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, d := range []streamOptions{{}, {Observable: true}, {Memory: 1 << 30}} {
				for _, m := range streamOracleMismatches(t, c.src, c.inputs, d, nil) {
					t.Error(m)
				}
			}
		})
	}
}

// TestGeneratedTSStrictAdoptionMutants checks that the comparisons catch each of
// strictAdoptionMutants.
func TestGeneratedTSStrictAdoptionMutants(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	node := tooltest.RequireNode(t)
	for _, m := range strictAdoptionMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			var applied atomic.Bool
			mutate := func(src string) string {
				out := m.mutate(src)
				if out != src {
					applied.Store(true)
				}
				return out
			}
			var found []string
			if m.stream {
				for _, c := range strictAdoptionStreams() {
					if c.name == m.on {
						found = streamOracleMismatches(t, c.src, c.inputs, streamOptions{}, mutate)
					}
				}
			} else {
				cases := slices.DeleteFunc(strictAdoptionCases(), func(c codegentest.Case) bool { return c.Name != m.on })
				found = codegentest.TSParsersRecoveryMismatches(t, node, cases, common.GenOptions{Expectations: true}, 0, false, mutate)
			}
			if !applied.Load() {
				t.Fatal("the mutation changes nothing")
			}
			if len(found) == 0 {
				t.Error("the comparison does not catch the mutant")
			}
		})
	}
}

// tsAdoptionMemoryScript prints the least memory limit under which a parse whose strict pass fails at
// its end succeeds.
const tsAdoptionMemoryScript = `
import { parseWithOptions } from "./parser.ts";

const input = "3a,;".repeat(400) + "%;";
let lo = 1, hi = 1 << 26;
while (lo < hi) {
  const m = Math.floor((lo + hi) / 2);
  if (parseWithOptions(input, { limits: { memory: m } }).node !== null) hi = m;
  else lo = m + 1;
}
console.log(lo);
`

// TestGeneratedTSStrictAdoptionMemory checks that the entries that a recovery pass takes over stay
// counted under a memory limit: the mutant that does not count them succeeds under a lower limit.
func TestGeneratedTSStrictAdoptionMemory(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	least := func(mutate func(string) string) (n int) {
		t.Helper()
		out := codegentest.RunTSGrammarScriptBundle(t, mustParse(adoptableGrammar), tsAdoptionMemoryScript, common.GenOptions{Start: "main"}, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
			b, err := codegentest.GenerateTSBundle(g, opts)
			if err != nil || mutate == nil {
				return b, err
			}
			mutated := mutate(string(b))
			if mutated == string(b) {
				return nil, fmt.Errorf("the mutation changes nothing")
			}
			return []byte(mutated), nil
		})
		if _, err := fmt.Sscan(out, &n); err != nil {
			t.Fatalf("%v: %q", err, out)
		}
		return n
	}
	counted := least(nil)
	if free := least(replaceOnce("    if (this.strictMemo !== null) this.alloc(this.strictMemo.bytes);\n", "")); free >= counted {
		t.Errorf("a parse that does not count the entries needs %d bytes, the parse %d", free, counted)
	}
}
