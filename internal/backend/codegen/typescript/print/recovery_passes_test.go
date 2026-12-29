package print_test

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// The passes of a parse with recovery enabled (spec/runtime/parsing.md#strict-first-recovery) in the
// generated TypeScript parsers: the strict pass, with every #recover inert, no insertion and the
// leaders of the strict analysis, and the recovery pass after a strict pass that fails. The parsers
// are compared with the engine, which runs the same passes: the trees, the errors, the recognitions,
// the compute units and, for Documents, the parses after edits with the parses from scratch.

// recoveryPassCases are the reproductions of the passes: grammars whose strict pass needs the
// leaders of the strict analysis (leaders, skip leaders), whose #recover in a lookahead recovers
// without an error (lookahead), whose ordered choice the strict pass decides differently from the
// recovering parse (ordered choice, recover takes over), whose passes both fail (both fail), that
// insert (inserts), that recover (recovers, lookahead recovers) and that reach the missing-token limit
// (limit).
var recoveryPassCases = []codegentest.Case{
	{Name: "leaders", Src: "rule a = main \"x\" / a \"w\" / \"a\"\nrule main = &\"(\" \"(\" #missing main / a\n", Inputs: []string{"axw", "ax", "a", "(ax", "("}},
	{Name: "skip leaders", Src: "rule a = main \"x\" / a \"w\" / \"a\"\nrule main = \"(\" #recover(skip=main \"z\") / a\n", Inputs: []string{"axw", "ax", "a", "(", "(axz"}},
	{Name: "lookahead", Src: "rule main = !(\"a\" #recover(skip=\"b\")) \"b\" $$\n", Inputs: []string{"b", "a"}},
	{Name: "ordered choice", Src: "rule main = (\"x\" \";\" #missing / \"x\" \"y\") $$\n", Inputs: []string{"xy", "x;", "x"}},
	{Name: "recover takes over", Src: "rule main = ((\"a\" \";\") #recover(skip=[^;]* \";\") / \"b\" \"c\" \";\") $$\n", Inputs: []string{"bc;", "a;", "x;"}},
	{Name: "both fail", Src: "rule main = (\"a\" \";\") #recover(skip=\"b\"+) \"!\" $$\n", Inputs: []string{"bb?", "ac", "a;!", "bb!"}},
	{Name: "inserts", Src: "rule main = \"x\" \";\" #missing \"y\" $$\n", Inputs: []string{"xy", "x", "xz", "x;y"}},
	{Name: "recovers", Src: "rule main = ((\"a\" \";\") #recover(skip=[^;]* \";\"))* $$\n", Inputs: []string{"a;b;a;", "x", "a;a;", ""}},
	{Name: "lookahead recovers", Src: "rule main = &(\"a\" #recover(skip=\"b\")) \"b\" $$\n", Inputs: []string{"b", "a"}},
	{Name: "limit", Src: "rule main = (\"x\" \";\" #missing)* \"y\" $$\n", Inputs: []string{"xxxxxxxxxxy", "x;x;y", "xy"}},
	{Name: "strict only", Src: "rule main = (item #recover(skip=[^;]* \";\"))* $$\nrule item = \"a\" \";\" #missing\n", Inputs: []string{"a;a;", "a;b;a;", "a", "a;x", "b"}},
	// The calls of rule word are pass-independent: the recovery pass of a Document reads the strict
	// memo's entries of them. Those of rule r are not: a call of r on "b" fails in the strict pass and
	// matches in the recovery pass.
	{Name: "pass-independent", Src: "rule main = (item / r)* $$\nrule item = word \";\" #missing\nrule word = [a-z]+\nrule r = \"a\" #recover(skip=[a-z])\n", Inputs: []string{"ab;cd;", "ab;cd", "b", "ab;b", "ab;cd;b;ef;"}},
}

// recoveryOptions are the options of the comparisons: no limit of missing tokens, which enables
// recovery for #recover only, and a limit that enables insertion, each with recovery and strict-only.
var recoveryOptions = []struct {
	missing int
	strict  bool
}{{0, false}, {8, false}, {0, true}, {8, true}}

// recoveryCasesFor returns the cases of cases that a run with the limit of missing tokens missing
// compares: with a positive limit only the grammars that use #missing, since only their parsers take
// one.
func recoveryCasesFor(cases []codegentest.Case, missing int) []codegentest.Case {
	if missing == 0 {
		return cases
	}
	var out []codegentest.Case
	for _, c := range cases {
		if strings.Contains(c.Src, "#missing") {
			out = append(out, c)
		}
	}
	return out
}

// TestGeneratedTSRecoveryPasses checks R1 and R3 for the generated TypeScript parsers: on the
// reproductions (the recovery corpus is TestGeneratedTSRecoveryPassesCorpus), with and without a limit of missing tokens, and strict-only,
// every parse returns the engine's result, recognition and compute units.
func TestGeneratedTSRecoveryPasses(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	node := tooltest.RequireNode(t)
	for _, o := range recoveryOptions {
		for _, m := range codegentest.TSParsersRecoveryMismatches(t, node, recoveryCasesFor(recoveryPassCases, o.missing), common.GenOptions{Expectations: true}, o.missing, o.strict, nil) {
			t.Errorf("limit %d, strict-only %v: %s", o.missing, o.strict, m)
		}
	}
}

// TestGeneratedTSRecoveryPassesOrdinary is TestGeneratedTSRecoveryPasses for the parsers without
// limit controls, which count no units.
func TestGeneratedTSRecoveryPassesOrdinary(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	node := tooltest.RequireNode(t)
	for _, o := range recoveryOptions {
		for _, m := range codegentest.TSParsersRecoveryMismatches(t, node, recoveryCasesFor(recoveryPassCases, o.missing), common.GenOptions{Expectations: true, NoLimitControls: true}, o.missing, o.strict, nil) {
			t.Errorf("limit %d, strict-only %v: %s", o.missing, o.strict, m)
		}
	}
}

// TestGeneratedTSRecoveryPassesDocument checks the two memos of a Document (spec/runtime/documents.md#recovery):
// on the reproductions, with and without a limit of missing tokens, and
// strict-only, the parses of a Document before and after edits return the parses from scratch of
// its text, which return the engine's.
func TestGeneratedTSRecoveryPassesDocument(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	node := tooltest.RequireNode(t)
	for _, o := range recoveryOptions {
		for _, m := range codegentest.TSParsersRecoveryMismatches(t, node, recoveryCasesFor(recoveryPassCases, o.missing), common.GenOptions{Expectations: true, Document: true}, o.missing, o.strict, nil) {
			t.Errorf("limit %d, strict-only %v: %s", o.missing, o.strict, m)
		}
	}
}

// recoveryMutants are changes of the library that break the passes, each with the comparison that
// must catch it: a strict pass that recovers, a parse that returns the recovery pass's error, a
// recovery pass whose units start again, a recovered result without the strict pass's error, a
// recovery pass that returns its stop at the missing-token limit, a strict pass that runs the insertion
// table, one that runs the Node table instead of the strict table, a strict-only parse that
// recovers, and a Document whose recovery pass reads the strict memo's entries of every rule, or
// stores its results in the strict memo.
var recoveryMutants = []struct {
	name, from, to string
	missing        int
	strict         bool
	document       bool
}{
	{"strict recovers", "p.strict = strict;", "p.strict = false;", 0, false, false},
	{"recovery error", "  if (!ok && failure !== null) return { node: null, error: failure };\n", "", 0, false, false},
	{"units reset", "      p.continueUnits(from);\n", "", 0, false, false},
	{"no strict diagnostic", "const errors = [es, ...withoutFirstEqual(", "const errors = [...withoutFirstEqual(", 0, false, false},
	{"limit error", "if (rec.stop !== null && rec.stop.err instanceof InsertionLimit) return passResult(strict, null, document);", "", 8, false, false},
	{"strict inserts", "runPass(g, strictEntry(r, own.seen, null), true, 0,", "runPass(g, forMissing(r, limit) ?? strictEntry(r, own.seen, null), true, limit,", 8, false, false},
	{"plain program", "return r.strict ?? { rule: r, seen, bodyGens };", "return { rule: r, seen, bodyGens };", 0, false, false},
	{"strict-only recovers", "if ((usedFeatures & featureRecovery) !== 0 && o !== null && o.withoutRecovery) {\n    return true;", "if ((usedFeatures & featureRecovery) !== 0 && o !== null && o.withoutRecovery && false) {\n    return true;", 8, true, false},
	{"shared memo", "r.strictId >= 0) {\n      return this.docStrict(r, pos", "true) {\n      return this.docStrict(r.strictId >= 0 ? r : { ...r, strictId: r.id }, pos", 0, false, true},
	{"one memo", "const memo = recovery ? document.recovery : document.strict;\n      memo.slots", "const memo = document.strict;\n      memo.slots", 0, false, true},
}

// TestGeneratedTSRecoveryPassesMutants checks that the comparisons of the passes catch each of
// recoveryMutants: a mutant is caught when its parsers differ from the engine on a result where the
// parsers of the library as it is do not, so a difference that the library has itself catches no
// mutant.
func TestGeneratedTSRecoveryPassesMutants(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	node := tooltest.RequireNode(t)
	type setup struct {
		missing          int
		strict, document bool
	}
	baseline := map[setup]map[string]bool{}
	for _, m := range recoveryMutants {
		k := setup{m.missing, m.strict, m.document}
		if baseline[k] != nil {
			continue
		}
		baseline[k] = map[string]bool{}
		opts := common.GenOptions{Expectations: true, Document: m.document}
		for _, x := range codegentest.TSParsersRecoveryMismatches(t, node, recoveryCasesFor(recoveryPassCases, m.missing), opts, m.missing, m.strict, nil) {
			baseline[k][x] = true
		}
	}
	for _, m := range recoveryMutants {
		known := baseline[setup{m.missing, m.strict, m.document}]
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			var applied atomic.Int32
			mutate := func(code string) string {
				if strings.Contains(code, m.from) {
					applied.Add(1)
				}
				return strings.Replace(code, m.from, m.to, 1)
			}
			opts := common.GenOptions{Expectations: true, Document: m.document}
			mism := codegentest.TSParsersRecoveryMismatches(t, node, recoveryCasesFor(recoveryPassCases, m.missing), opts, m.missing, m.strict, mutate)
			if applied.Load() == 0 {
				t.Fatalf("no generated parser has %q", m.from)
			}
			if !slices.ContainsFunc(mism, func(x string) bool { return !known[x] }) {
				t.Errorf("the comparison does not catch the mutant")
			}
		})
	}
}

// TestGeneratedTSWithoutRecovery checks the option withoutRecovery: it takes precedence over a
// positive missingTokens in either order, a negative missingTokens is still an error, a value that
// is not a boolean is an error, a parser of a grammar with neither #recover nor #missing takes it,
// and a Document takes it at construction, so that a parse that changes it fails.
func TestGeneratedTSWithoutRecovery(t *testing.T) {
	t.Parallel()
	g := mustParse("rule main = (item #recover(skip=[^;]* \";\"))* $$\nrule item = \"a\" \";\" #missing\n")
	const script = `import { parseWithOptions, createDocument } from "./parser.ts";
const show = (r) => (r.node === null ? "null" : "node") + " " + (r.error === null ? "ok" : r.error.name + ": " + r.error.message.replace(/\n/g, " | "));
console.log("strict", show(parseWithOptions("a;b;", { withoutRecovery: true, missingTokens: 8 })));
console.log("strict first", show(parseWithOptions("a;b;", { missingTokens: 8, withoutRecovery: true })));
console.log("strict valid", show(parseWithOptions("a;a;", { withoutRecovery: true })));
console.log("recovery", show(parseWithOptions("a;b;", { missingTokens: 8 })));
console.log("negative", show(parseWithOptions("a;", { withoutRecovery: true, missingTokens: -1 })));
console.log("not boolean", show(parseWithOptions("a;", { withoutRecovery: 1 })));
const d = createDocument("a;b;", { withoutRecovery: true });
console.log("document", show(d.document.parse()));
console.log("document change", show(d.document.parse({ withoutRecovery: false })));
const r = createDocument("a;b;", {});
console.log("document recovers", show(r.document.parse()));
console.log("document change back", show(r.document.parse({ withoutRecovery: true })));
`
	got := codegentest.RunTSGrammarScriptWith(t, g, script, common.GenOptions{Start: "main", Document: true, Expectations: true})
	want := `strict null SyntaxError: 1:3: syntax error: expected end of input, "a"
strict first null SyntaxError: 1:3: syntax error: expected end of input, "a"
strict valid node ok
recovery node SyntaxErrors: 1:3: syntax error: expected end of input, "a" | 1:3: syntax error: expected "a"
negative null Error: missing token limit must be nonnegative
not boolean null Error: withoutRecovery must be a boolean
document null SyntaxError: 1:3: syntax error: expected end of input, "a"
document change null Error: document parse cannot change recovery
document recovers node SyntaxErrors: 1:3: syntax error: expected end of input, "a" | 1:3: syntax error: expected "a"
document change back null Error: document parse cannot change recovery
`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	plain := mustParse("rule main = \"a\" $$\n")
	const plainScript = `import { parseWithOptions } from "./parser.ts";
for (const x of ["a", "b"]) {
  const r = parseWithOptions(x, { withoutRecovery: true });
  console.log(x, r.node === null ? "null" : "node", r.error === null ? "ok" : r.error.message);
}
`
	if got, want := codegentest.RunTSGrammarScript(t, plain, plainScript), "a node ok\nb null 1:1: syntax error: expected \"a\"\n"; got != want {
		t.Errorf("grammar without recovery: got\n%s\nwant\n%s", got, want)
	}
}

// TestGeneratedTSDocumentSharesStrictEntries checks the statistics of the passes of a Document parse
// and that the recovery pass reads the strict memo's entries of pass-independent rules: the totals
// are the sums of the passes, the recovery pass of the first parse, whose strict pass fails, reuses
// strict entries that the recovery memo does not hold yet, the parse after an edit reuses entries in
// both passes, and a parse whose strict pass succeeds has no recovery pass.
func TestGeneratedTSDocumentSharesStrictEntries(t *testing.T) {
	t.Parallel()
	g := mustParse("rule main = (item / r)* $$\nrule item = word \";\" #missing\nrule word = [a-z]+\nrule r = \"a\" #recover(skip=[a-z])\n")
	const script = `import { createDocument } from "./parser.ts";
const d = createDocument("ab;cd;b", { missingTokens: 4 }).document;
const keys = ["evaluated", "reused", "memoHits", "resumedElements"];
const show = (name) => {
  const r = d.parse();
  const s = d.stats();
  const sums = keys.every((k) => s[k] === s.strict[k] + s.recovery[k]);
  console.log(name, r.node === null ? "null" : "node", r.error === null ? "ok" : r.error.name, "sums", sums,
    "strict", s.strict.evaluated > 0, s.strict.memoHits, "recovery", s.recovery.evaluated > 0, s.recovery.memoHits);
};
show("first");
d.edit(7, 7, "x");
show("edited");
d.edit(0, 8, "ab;");
show("valid");
`
	got := codegentest.RunTSGrammarScriptWith(t, g, script, common.GenOptions{Start: "main", Document: true})
	var hits [3][2]int
	for i, l := range strings.Split(strings.TrimSpace(got), "\n") {
		var name, node, err, sums, strictRan, recoveryRan string
		if i >= 3 {
			t.Fatalf("got %q", got)
		}
		if _, e := fmt.Sscanf(l, "%s %s %s sums %s strict %s %d recovery %s %d", &name, &node, &err, &sums, &strictRan, &hits[i][0], &recoveryRan, &hits[i][1]); e != nil {
			t.Fatalf("line %d: %q: %v", i, l, e)
		}
		wantErr, wantRecovery := "SyntaxErrors", "true"
		if i == 2 {
			wantErr, wantRecovery = "ok", "false"
		}
		if node != "node" || err != wantErr || sums != "true" || strictRan != "true" || recoveryRan != wantRecovery {
			t.Errorf("line %d: %q", i, l)
		}
	}
	if hits[0][1] == 0 {
		t.Errorf("the recovery pass of the first parse reuses no strict entry of word")
	}
	if hits[1][0] == 0 || hits[1][1] == 0 {
		t.Errorf("the passes of the parse after the edit reuse %v entries", hits[1])
	}
	if hits[2][1] != 0 {
		t.Errorf("a parse without a recovery pass reuses %d entries in it", hits[2][1])
	}
}

// TestGeneratedTSRecoveredErrorsDrop checks the errors of a recovered result: the strict pass's error
// leads them, the first recovered error equal to it is dropped and only that one, errors are equal
// when they have the same position and the same @error messages, or with no messages the same
// expected items, and a stop at the missing-token limit returns the strict pass's error.
func TestGeneratedTSRecoveredErrorsDrop(t *testing.T) {
	t.Parallel()
	g := mustParse("rule main = l $$\nrule l = \"[\" l \"]\" #missing / \"\"\n")
	const script = `import { parseWithOptions } from "./parser.ts";
const show = (r) => (r.node === null ? "null" : "node") + " " + (r.error === null ? "ok" : r.error.name + ": " + r.error.message.replace(/\n/g, " | "));
for (const x of ["[[", "[", "[[]", "[]"]) console.log(JSON.stringify(x), show(parseWithOptions(x, { missingTokens: 8, expectations: true })));
console.log("limit", show(parseWithOptions("[[", { missingTokens: 1, expectations: true })));
`
	got := codegentest.RunTSGrammarScriptWith(t, g, script, common.GenOptions{Start: "main", Expectations: true})
	// With expectations, the strict error of "[[" and "[" expects more than the insertions do, so
	// no insertion error is dropped; that of "[[]" equals the insertion at its end. Without them every
	// error at one position is equal, and only the first insertion error of "[[" is dropped.
	want := `"[[" node SyntaxErrors: 1:3: syntax error: expected "[", "]" | 1:3: syntax error: expected "]" | 1:3: syntax error: expected "]"
"[" node SyntaxErrors: 1:2: syntax error: expected "[", "]" | 1:2: syntax error: expected "]"
"[[]" node SyntaxErrors: 1:4: syntax error: expected "]"
"[]" node ok
limit null SyntaxError: 1:3: syntax error: expected "[", "]"
`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// A parser that records no expectations reports none.
	const bare = `import { parseWithOptions } from "./parser.ts";
const r = parseWithOptions("[[", { missingTokens: 8 });
console.log(r.error.errors.map((e) => e.message).join(" | "));
`
	if got, want := codegentest.RunTSGrammarScriptRaw(t, g, bare, common.GenOptions{Start: "main"}), "1:3: syntax error | 1:3: syntax error\n"; got != want {
		t.Errorf("without expectations: got %q, want %q", got, want)
	}
	// Under an @error label the label is what is reported: the strict error of "[" expects "[" and
	// the insertion error "]", both hidden by the label, so the insertion error is dropped.
	labelled := mustParse("rule main = l $$\nrule l = \"[\" l c / \"\"\nrule c = \"]\" #missing @error(message=\"want ]\")\n")
	const labelledScript = `import { parseWithOptions } from "./parser.ts";
const s = parseWithOptions("[", { withoutRecovery: true, expectations: true }).error;
console.log("strict", s.pos, JSON.stringify(s.expected), JSON.stringify(s.messages));
const r = parseWithOptions("[", { missingTokens: 8, expectations: true });
for (const e of r.error.errors) console.log(e.pos, JSON.stringify(e.expected), JSON.stringify(e.messages));
`
	got = codegentest.RunTSGrammarScriptWith(t, labelled, labelledScript, common.GenOptions{Start: "main", Expectations: true})
	if want := "strict 1 [\"\\\"[\\\"\"] [\"want ]\"]\n1 [\"\\\"[\\\"\"] [\"want ]\"]\n"; got != want {
		t.Errorf("labelled: got\n%s\nwant\n%s", got, want)
	}
}

// TestGeneratedTSRecoveryPassesDefaultBudget checks that the default compute limit caps each pass on
// its own: a parse whose passes each stay within the default of one pass, and together exceed it,
// recovers, and a library that keeps the default of one pass for both stops it; a parse whose strict
// pass spends little and whose recovery pass exceeds its own default stops in the recovery pass, and
// a library that gives the recovery pass what the strict pass left of its default recovers it. Both
// hold for a parse and a recognition. The first also holds of a parser that counts its input for the
// default before the parse (ts-settled-limit off).
func TestGeneratedTSRecoveryPassesDefaultBudget(t *testing.T) {
	t.Parallel()
	mutants := map[string][2]string{
		"one default for both passes": {"if (strict.p !== null) control?.addPass(strict.p.units);", ""},
		"cumulative defaults":         {"    this.base = units;\n    this.limit = units + one;", "    this.base = this.limit;\n    this.limit += one;"},
	}
	bundle := func(mutant string) func(*ast.Grammar, common.GenOptions) ([]byte, error) {
		return func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
			code, err := codegentest.GenerateTSBundle(g, o)
			if err != nil || mutant == "" {
				return code, err
			}
			m := mutants[mutant]
			if strings.Count(string(code), m[0]) != 1 {
				return nil, fmt.Errorf("the library has no single %q", m[0])
			}
			return []byte(strings.Replace(string(code), m[0], m[1], 1)), nil
		}
	}
	// outcomes prints, for each input, the units of the strict-only parse and of the parse, both
	// without a limit, the default of a pass, and the outcomes of a parse and a recognition under the
	// default limit: "recovered", "compute" for a compute stop, or the error.
	const outcomes = `import * as p from "./parser.ts";
const outcome = (e: Error | null): string => e instanceof p.SyntaxErrors ? "recovered" : e instanceof p.ParseInterruptionError && e.kind === "compute-limit" ? "compute" : String(e);
for (const input of INPUTS) {
  const strict = { units: 0, strictUnits: 0, recoveryUnits: 0 }, total = { units: 0, strictUnits: 0, recoveryUnits: 0 };
  p.parseWithOptions(input, { withoutRecovery: true, limits: { compute: p.Unlimited }, computeReport: strict });
  const all = p.parseWithOptions(input, { limits: { compute: p.Unlimited }, computeReport: total });
  const one = Math.max(1 << 20, 1024 * input.length);
  console.log(strict.units, total.units, one, outcome(all.error), outcome(p.parse(input).error), outcome(p.recognizeWithOptions(input, {})));
}
`
	type row struct {
		strict, total, one          uint64
		unlimited, parse, recognize string
	}
	runWith := func(src string, inputs []string, mutant string, opts common.GenOptions) []row {
		quoted := make([]string, len(inputs))
		for i, in := range inputs {
			quoted[i] = fmt.Sprintf("%q", in)
		}
		script := strings.Replace(outcomes, "INPUTS", "["+strings.Join(quoted, ", ")+"]", 1)
		out := codegentest.RunTSGrammarScriptBundle(t, mustParse(src), script, opts, bundle(mutant))
		var rows []row
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			var r row
			if _, err := fmt.Sscan(line, &r.strict, &r.total, &r.one, &r.unlimited, &r.parse, &r.recognize); err != nil {
				t.Fatalf("%q: %v", line, err)
			}
			rows = append(rows, r)
		}
		return rows
	}
	run := func(src string, inputs []string, mutant string) []row {
		return runWith(src, inputs, mutant, common.GenOptions{Start: "main", Recognize: true})
	}
	// Each character runs a lookahead of many literals, so a pass costs about as many units per
	// character as the default allows.
	even := "rule main = c* end\nrule c = !(" + strings.Repeat(`"a" `, 700) + "\"b\") [a-z]\nrule end = \".\" #recover(skip=\"!\")\n"
	evenInput := []string{strings.Repeat("a", 2000) + "!"}
	// The strict pass fails at the first character; the recovery pass skips it and runs, at every
	// character after it, a lookahead that reads up to 2000 characters, more than the default of a
	// character.
	heavy := "rule main = first c* $$\nrule first = \"x\" #recover(skip=\"!\")\nrule c = !(" + strings.Repeat(`"a" `, 2000) + "\"b\") [a-z]\n"
	heavyInput := []string{"!" + strings.Repeat("a", 10000)}

	r := run(even, evenInput, "")[0]
	if r.unlimited != "recovered" || r.strict > r.one || r.total-r.strict > r.one || r.total <= r.one {
		t.Fatalf("units of the passes within a default each: %+v", r)
	}
	if r.parse != "recovered" || r.recognize != "recovered" {
		t.Errorf("passes within a default each: %+v", r)
	}
	counted := common.GenOptions{Start: "main", Recognize: true, NoOpt: []string{"ts-settled-limit"}}
	if c := runWith(even, evenInput, "", counted)[0]; c.parse != "recovered" || c.recognize != "recovered" {
		t.Errorf("passes within a default each, with the input counted before the parse: %+v", c)
	}
	if m := run(even, evenInput, "one default for both passes")[0]; m.parse != "compute" || m.recognize != "compute" {
		t.Errorf("one default for both passes: mutant not caught: %+v", m)
	}

	r = run(heavy, heavyInput, "")[0]
	if recovery := r.total - r.strict; r.unlimited != "recovered" || r.strict > r.one/100 || recovery <= r.one || recovery >= 2*r.one-r.strict {
		t.Fatalf("units of a recovery pass past its default: %+v", r)
	}
	if r.parse != "compute" || r.recognize != "compute" {
		t.Errorf("a recovery pass past its default: %+v", r)
	}
	if m := run(heavy, heavyInput, "cumulative defaults")[0]; m.parse != "recovered" || m.recognize != "recovered" {
		t.Errorf("cumulative defaults: mutant not caught: %+v", m)
	}
}

// tsPassLimitScript runs the parse RUN of an input whose recovery pass exceeds any limit here: strict-only
// and without a limit, then under the default compute limit and under an explicit one past the units of
// the strict pass. It prints the units of the strict pass, the default of a pass over the input, the
// explicit limit, and for each of the two stops the limit and the units of its error, the units of the
// report and the pass that its error names.
const tsPassLimitScript = `import * as p from "./parser.ts";
const input = "!" + "a".repeat(10000);
const run = (options: any): Error | null => { RUN };
const strict = { units: 0, strictUnits: 0, recoveryUnits: 0 };
run({ withoutRecovery: true, limits: { compute: p.Unlimited }, computeReport: strict });
const explicit = strict.units + (1 << 20);
const out = [strict.units, Math.max(1 << 20, 1024 * input.length), explicit];
for (const compute of [0, explicit]) {
  const report = { units: 0, strictUnits: 0, recoveryUnits: 0 };
  const e = run({ limits: { compute }, computeReport: report });
  if (!(e instanceof p.ParseInterruptionError) || e.kind !== "compute-limit") throw new Error("compute " + compute + ": " + e);
  out.push(e.limit, e.used, report.units, e.pass);
}
console.log(...out);
`

// TestGeneratedTSRecoveryPassStopUnits checks what a compute stop in the recovery pass reports, for a
// parse, a recognition, a Document and a stream: under the default limit, which caps each pass on its
// own, the default and the units of the recovery pass, and under an explicit limit, which caps the sum
// of the passes, that limit and the units of both; either error names the recovery pass. The mutant whose error counts the strict pass under
// the default limit is caught.
func TestGeneratedTSRecoveryPassStopUnits(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	// The strict pass fails at the first character. The recovery pass skips it and runs, at every
	// character after it, a lookahead that reads up to 2000 characters.
	rules := "rule c = (!(" + strings.Repeat(`"a" `, 2000) + "\"b\") [a-z]) #recover(skip=\"!\")\n"
	const parse = `return p.parseWithOptions(input, options).error;`
	const recognize = `return p.recognizeWithOptions(input, options);`
	const document = `const { withoutRecovery, ...rest } = options;
  const { document: d, error } = p.createDocument(input, { withoutRecovery });
  if (d === null) throw error;
  return d.parse(rest).error;`
	const stream = `const { stream: s, error } = p.createStream(options);
  if (s === null) throw error;
  return s.feed(new TextEncoder().encode(input), true).error;`
	for _, c := range []struct {
		name, main, run string
		opts            common.GenOptions
		generate        func(*ast.Grammar, common.GenOptions) ([]byte, error)
	}{
		{"parse", "rule main = c* $$\n", parse, common.GenOptions{Start: "main"}, codegentest.GenerateTSBundle},
		{"parse, input counted", "rule main = c* $$\n", parse, common.GenOptions{Start: "main", NoOpt: []string{"ts-settled-limit"}}, codegentest.GenerateTSBundle},
		{"recognize", "rule main = c* $$\n", recognize, common.GenOptions{Start: "main", Recognize: true}, codegentest.GenerateTSBundle},
		{"document", "rule main = c* $$\n", document, common.GenOptions{Start: "main", Document: true}, codegentest.GenerateTSBundle},
		{"stream", "rule main = c* #stream $$\n", stream, common.GenOptions{Start: "main"}, codegentest.GenerateTSStreamBundle},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			type stop struct {
				limit, used, units uint64
				pass               string
			}
			run := func(mutate func(string) string) (strict, one, explicit uint64, byDefault, byExplicit stop) {
				script := strings.Replace(tsPassLimitScript, "RUN", c.run, 1)
				out := codegentest.RunTSGrammarScriptBundle(t, mustParse(c.main+rules), script, c.opts, func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
					code, err := c.generate(g, o)
					if err != nil || mutate == nil {
						return code, err
					}
					return []byte(mutate(string(code))), nil
				})
				d, e := &byDefault, &byExplicit
				if _, err := fmt.Sscan(out, &strict, &one, &explicit, &d.limit, &d.used, &d.units, &d.pass, &e.limit, &e.used, &e.units, &e.pass); err != nil {
					t.Fatalf("%q: %v", out, err)
				}
				return
			}
			strict, one, explicit, d, e := run(nil)
			if strict == 0 {
				t.Fatal("the strict pass counts no units")
			}
			// The default of a stream is that of the input demanded before the stop.
			if d.limit != one && (c.name != "stream" || d.limit < 1<<20 || d.limit > one) {
				t.Errorf("default limit: the error reports the limit %d, want %d", d.limit, one)
			}
			if d.used <= d.limit || d.used != d.units-strict {
				t.Errorf("default limit %d: the error reports %d units, want the %d of the recovery pass", d.limit, d.used, d.units-strict)
			}
			if e.limit != explicit || e.used <= e.limit || e.used != e.units {
				t.Errorf("explicit limit %d: the error reports the limit %d and %d units, want the %d of both passes", explicit, e.limit, e.used, e.units)
			}
			if d.pass != "recovery" || e.pass != "recovery" {
				t.Errorf("the errors name the %s pass under the default limit and the %s pass under an explicit one, want the recovery pass", d.pass, e.pass)
			}
			sum := replaceOnce(`"compute-limit", this.limit - this.base, units - this.base, 0`, `"compute-limit", this.limit, units, 0`)
			if strict, _, _, d, _ := run(sum); d.used == d.units-strict {
				t.Errorf("the mutant that reports the sum under the default limit is not caught: %+v", d)
			}
		})
	}
}

// TestGeneratedTSDocumentRecoveryMemoRules checks how a Document keeps its two memos when a parse
// does not keep both. A recovery pass that stops at the missing-token limit clears the recovery memo
// and keeps the strict memo, so that the next parse of the same text reuses the strict pass's
// entries. Under a memory limit the recovery memo is a cache that the strict pass releases before
// it stops: a Document that recovered before parses valid text under every limit under which a
// Document with recovery off, with the same history, does. Each rule has a mutant that the checks
// catch.
func TestGeneratedTSDocumentRecoveryMemoRules(t *testing.T) {
	t.Parallel()
	g := mustParse("rule main = (item / r)* $$\nrule item = word \";\" #missing \".\" #missing\nrule word = [a-z]+\nrule r = \"a\" #recover(skip=[a-z])\n")
	// The first text needs two insertions, over the limit of one; the second recovers by skips, which
	// fills the recovery memo, and the edit after it makes the text valid.
	const script = `import * as p from "./parser.ts";
const d = p.createDocument("ab", { missingTokens: 1 }).document;
const first = d.parse();
const again = d.parse();
const s = d.stats();
console.log("limit", first.error instanceof p.SyntaxError, again.error instanceof p.SyntaxError, s.strict.evaluated, s.strict.reused > 0, s.recovery.evaluated > 0);
const history = (withoutRecovery: boolean) => {
  const x = p.createDocument("ab;.cd;.xy", { withoutRecovery }).document;
  x.parse();
  x.edit(8, 10, "");
  return x;
};
const fits = (withoutRecovery: boolean, memory: number) => history(withoutRecovery).parse({ limits: { memory } }).error === null;
const h = (history(false) as any).memo.recovery.retainedBytes();
let lo = 0, hi = 1 << 24;
while (lo + 1 < hi) { const m = Math.floor((lo + hi) / 2); if (fits(true, m)) hi = m; else lo = m; }
// From the least limit of recovery off on, through the limits under which the recovery memo fits at
// the start of the parse but not with the parse's own storage, the Document with recovery parses.
let all = true;
for (let m = hi; m <= hi + h; m++) if (!fits(false, m)) all = false;
const a = history(false), b = history(true);
a.parse({ limits: { memory: hi } });
b.parse({ limits: { memory: hi } });
const same = a.stats().strict.reused === b.stats().strict.reused && b.stats().strict.reused > 0;
console.log("memory", h > 0, all, same, fits(true, hi - 1));
`
	mutants := map[string][2]string{
		"the stop clears both memos": {"    if (!kept) document?.clear();\n", "    document?.clear();\n"},
		"the recovery memo stays":    {"      control.releasable = () => {", "      if (false) control.releasable = () => {"},
		"both memos dropped":         {"if (!control.retain(() => this.strictBytes())) {", "if (!control.retain(() => this.retainedBytes())) {"},
	}
	run := func(mutant string) string {
		bundle := func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
			code, err := codegentest.GenerateTSBundle(g, o)
			if err != nil || mutant == "" {
				return code, err
			}
			m := mutants[mutant]
			if strings.Count(string(code), m[0]) != 1 {
				return nil, fmt.Errorf("the library has no single %q", m[0])
			}
			return []byte(strings.Replace(string(code), m[0], m[1], 1)), nil
		}
		return strings.TrimSpace(codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main", Document: true}, bundle))
	}
	got := run("")
	lines := strings.Split(got, "\n")
	if len(lines) != 2 {
		t.Fatalf("got %q", got)
	}
	type stop struct {
		strictErr, againErr string
		evaluated           int
		reused, recovered   string
	}
	scan := func(line string) stop {
		var s stop
		if _, err := fmt.Sscanf(line, "limit %s %s %d %s %s", &s.strictErr, &s.againErr, &s.evaluated, &s.reused, &s.recovered); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		return s
	}
	if s := scan(lines[0]); s.strictErr != "true" || s.againErr != "true" || s.reused != "true" || s.recovered != "true" {
		t.Errorf("a stop at the missing-token limit: %q, want the strict errors, a strict pass that reuses entries and a recovery pass", lines[0])
	}
	if lines[1] != "memory true true true false" {
		t.Errorf("the recovery memo under a memory limit: %q, want the recovery memo held, a parse from the least limit of recovery off on, the reuse of recovery off at it, and no parse below it", lines[1])
	}
	if m := strings.Split(run("the stop clears both memos"), "\n")[0]; scan(m).reused != "false" {
		t.Errorf("the stop clears both memos: mutant not caught: %q", m)
	}
	for _, name := range []string{"the recovery memo stays", "both memos dropped"} {
		if m := strings.Split(run(name), "\n")[1]; m == lines[1] {
			t.Errorf("%s: mutant not caught: %q", name, m)
		}
	}
}
