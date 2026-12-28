package print_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// strictReadGrammar is a grammar whose text strictReadText fails the strict pass: the strict memo
// holds the pass-independent a and k at 6 and 7, and the recovery pass of item at 6 reads the strict
// k at 7 in its skip.
const strictReadGrammar = `rule main = (pre / item)* $$
rule pre  = "@" #recover(skip=&k k ";")
rule item = stmt #recover(skip="+" &k k [^;]* ";")
rule stmt = a "!" ";" / a "?" ";" / w ";"
rule a    = ("+" k / "-") => 1
rule k    = w "_"?
rule w    = [a-z]+
`

const strictReadText = "zz;-?;+abcdefgh%;"

// tsStrictReadScript parses the text in a Document with recovery and in one without, and again after
// each of 130 edits that replace the ";" at 16 by ";", which drop the recovery entry of item at 6 and
// keep the strict entries of a and k, and after one that replaces the "+" at 6 by "+", which drops
// the strict a at 6 and keeps the strict k at 7. It prints, for each parse, the evaluations and memo
// hits of the strict pass of both Documents.
const tsStrictReadScript = `
import { createDocument } from "./parser.ts";

const run = (withoutRecovery: boolean) => {
  const d = createDocument(TEXT, { expectations: true, withoutRecovery }).document!;
  const out: string[] = [];
  const parse = () => {
    const r = d.parse();
    if (r.error === null || (r.error.name !== "SyntaxError" && r.error.name !== "SyntaxErrors")) throw new Error("parse: " + String(r.error));
    const s = d.stats().strict;
    out.push(s.evaluated + "/" + s.memoHits);
  };
  parse();
  for (let i = 0; i < 130; i++) {
    d.edit(16, 17, ";");
    parse();
  }
  d.edit(6, 7, "+");
  parse();
  return out;
};
const on = run(false), off = run(true);
for (let i = 0; i < on.length; i++) console.log(i, on[i], off[i]);
`

// strictReadRun runs tsStrictReadScript on the Document parser of strictReadGrammar, changed by mutate
// if not nil, and returns the parses whose strict passes differ between the two Documents.
func strictReadRun(t *testing.T, mutate func(string) string) []string {
	t.Helper()
	g := mustParse(strictReadGrammar)
	script := strings.Replace(tsStrictReadScript, "TEXT", `"`+strictReadText+`"`, 1)
	out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main", Expectations: true, Document: true}, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
		b, err := codegentest.GenerateTSBundle(g, opts)
		if err != nil || mutate == nil {
			return b, err
		}
		mutated := mutate(string(b))
		if mutated == string(b) {
			t.Fatal("the mutation changes nothing")
		}
		return []byte(mutated), nil
	})
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 132 {
		t.Fatalf("%d parses, want 132:\n%s", len(lines), out)
	}
	var differ []string
	for _, l := range lines {
		if f := strings.Fields(l); len(f) != 3 || f[1] != f[2] {
			differ = append(differ, l)
		}
	}
	return differ
}

// TestGeneratedTSDocumentStrictReadOnly checks that a recovery pass of a Document reads the strict
// memo without changing it: the strict pass of every parse evaluates and reuses what the strict pass
// of a Document without recovery does, also after more than 128 edits, when a strict entry that the
// recovery passes read lags behind and no lookup finds it. The mutant that applies the pending edits
// to the strict entry in place, which records that it accounts for them, as the read once did, lets
// the last strict pass find the strict k at 7.
func TestGeneratedTSDocumentStrictReadOnly(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	for _, l := range strictReadRun(t, nil) {
		t.Errorf("the strict passes differ (parse, with recovery, without): %s", l)
	}
	copied := "    const c: MemoEntry = { ...s, next: null };\n"
	inPlace := func(src string) string {
		if strings.Count(src, copied) != 1 {
			t.Fatalf("the library has %d of %q, want 1", strings.Count(src, copied), copied)
		}
		return strings.Replace(src, copied, "    const c: MemoEntry = s;\n", 1)
	}
	if len(strictReadRun(t, inPlace)) == 0 {
		t.Error("the mutant that advances the strict entry in place changes no strict pass")
	}
}

// strictDocRun runs script on the Document parser of the grammar src, changed by mutate if not nil, and
// returns the lines that it prints.
func strictDocRun(t *testing.T, src, script string, mutate func(string) string) []string {
	t.Helper()
	opts := common.GenOptions{Start: "main", Expectations: true, Document: true}
	out := codegentest.RunTSGrammarScriptBundle(t, mustParse(src), script, opts, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
		b, err := codegentest.GenerateTSBundle(g, opts)
		if err != nil || mutate == nil {
			return b, err
		}
		mutated := mutate(string(b))
		if mutated == string(b) {
			t.Fatal("the mutation changes nothing")
		}
		return []byte(mutated), nil
	})
	return strings.Split(strings.TrimSuffix(out, "\n"), "\n")
}

// strictOneValueGrammars are grammars whose pair, which recovers, makes a node with the value of the
// pass-independent word at a position twice: from two calls of word, or from one of word and one of
// alias, whose entry holds the node of word.
var strictOneValueGrammars = map[string]string{
	"one entry":   strictOneValueRules + "rule pair Pair = &p:word q:word (\";\" #recover(skip=\"!\")) => Pair{P: $p, Q: $q}\n",
	"two entries": strictOneValueRules + "rule pair Pair = &p:word q:alias (\";\" #recover(skip=\"!\")) => Pair{P: $p, Q: $q}\nrule alias = word\n",
}

const strictOneValueRules = `type Pair = { P node[string]; Q node[string] }
rule main = (pair / bad)* $$
rule bad  = "#" #recover(skip="?"+)
rule word = ([a-z]+ "_"?) #atomic
`

// tsStrictOneValueScript parses a valid text, whose strict pass stores the entries of word, and then
// the text with an error inserted before them, which its strict pass does not pass. It prints, for the
// Document and for a parse of the text from scratch, how many nodes hold two nodes, and how many of
// them hold one node twice.
const tsStrictOneValueScript = `
import { createDocument, parse } from "./parser.ts";

const count = (root: any): string => {
  const seen = new Set<any>();
  let pairs = 0, same = 0;
  const todo: any[] = [root];
  while (todo.length !== 0) {
    const n = todo.pop();
    if (n === null || typeof n !== "object" || seen.has(n)) continue;
    seen.add(n);
    const held = (n.vals ?? []).filter((v: any) => v !== null && typeof v === "object");
    if (held.length === 2) {
      pairs++;
      if (held[0] === held[1]) same++;
    }
    todo.push(...(n.children ?? []), ...(n.vals ?? []));
  }
  return pairs + " " + same;
};
const d = createDocument("ab;cd;ef;").document!;
const first = d.parse();
if (first.error !== null) throw first.error;
d.edit(0, 0, "??");
console.log("document", count(d.parse().node), d.stats().recovery.memoHits > 0);
console.log("scratch", count(parse("??ab;cd;ef;").node), true);
`

// TestGeneratedTSDocumentStrictReadOneValue checks that the reads of the strict memo in one recovery
// pass return one node for one node of the strict pass, also when an edit moved the entries, so that the
// pass must move their values: two captures of one value at one position hold one node, whether they read
// one entry or two that share it, as in a parse from scratch, whose memo answers the second call. The
// mutant that moves the value again at each read gives them two.
func TestGeneratedTSDocumentStrictReadOneValue(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	want := []string{"document 3 3 true", "scratch 3 3 true"}
	for name, src := range strictOneValueGrammars {
		if got := strictDocRun(t, src, tsStrictOneValueScript, nil); !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
		if got := strictDocRun(t, src, tsStrictOneValueScript, movesEachRead); slices.Equal(got, want) {
			t.Errorf("%s: the mutant that moves the value at each read gives the same nodes", name)
		}
	}
}

// movesEachRead is the mutant of a Document parser whose passes move the value of an entry again at each
// read, in place of keeping the copies of the nodes that they moved (DocumentParser.movedValue), and
// that takes no two copies for one value.
func movesEachRead(src string) string {
	src = strings.Replace(src, "      const done = moved.get(k);\n", "      const got = moved.get(k), done = todo.length === 0 ? undefined : got;\n", 1)
	src = strings.Replace(src, "      const done = moved.get(n);\n", "      const done = undefined as Node | undefined;\n", 1)
	return strings.Replace(src, "return x !== undefined && y !== undefined && ", "return false && ", 1)
}

// strictMissingGrammar is a grammar whose item reaches #missing, but no #recover: it is
// pass-independent in a parse without insertion only.
const strictMissingGrammar = `rule main = (item / bad)* $$
rule bad  = "#" #recover(skip="?"+)
rule item = word ";" #missing
rule word = [a-z]+ "_"?
`

// tsStrictMissingScript parses a valid text of n items and then the text with an error inserted before
// them, and prints the evaluations of the recovery pass, without insertion and with it.
const tsStrictMissingScript = `
import { createDocument } from "./parser.ts";

const evaluated = (n: number, missingTokens: number): number => {
  const d = createDocument("ab;".repeat(n), { missingTokens }).document!;
  const first = d.parse();
  if (first.error !== null) throw first.error;
  d.edit(0, 0, "?");
  if (d.parse().node === null) throw new Error("the parse does not recover");
  return d.stats().recovery.evaluated;
};
console.log("without insertion", evaluated(12, 0) - evaluated(4, 0));
console.log("with insertion", evaluated(12, 4) - evaluated(4, 4) >= 8);
`

// TestGeneratedTSDocumentStrictReadMissing checks that the recovery pass of a Document reads the strict
// entries of a rule that reaches #missing when it does not insert, as the engine's does: its
// evaluations then do not grow with the items after the error. A pass that inserts evaluates each item.
func TestGeneratedTSDocumentStrictReadMissing(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	want := []string{"without insertion 0", "with insertion true"}
	if got := strictDocRun(t, strictMissingGrammar, tsStrictMissingScript, nil); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// strictTwinGrammar is a grammar whose skip calls main at the position of its call, so that the
// program and the strict program have different leaders, and different value-free twins before that of
// word.
const strictTwinGrammar = `rule a    = main "x" / a "w" / "a"
rule main = "(" #recover(skip=main "z") / &a a / &main "q" / &word word "!"
rule word = [b-y]+ "_"?
`

// The lines of a generated parser that make the rules of its tables and set their strict IDs.
var (
	tsRuleLine     = regexp.MustCompile(`(?m)^const ([A-Z])(\d+) = mkRule\(\d+, "(\w+)", .*, (true|false), \[\]\);$`)
	tsStrictIDLine = regexp.MustCompile(`(?m)^([RI])(\d+)\.strictId = (\d+);$`)
)

// TestGeneratedTSStrictIDs checks that the strict ID of each rule of a Document parser is the ID of the
// rule of the same name and value form in the strict table, in a grammar where the two differ, and that
// the pass-dependent rules have none.
func TestGeneratedTSStrictIDs(t *testing.T) {
	t.Parallel()
	b, err := codegentest.GenerateTSBundle(mustParse(strictTwinGrammar), common.GenOptions{Start: "main", Document: true})
	if err != nil {
		t.Fatal(err)
	}
	form := map[string]string{} // the name and value form of a rule, by its table and ID
	for _, m := range tsRuleLine.FindAllStringSubmatch(string(b), -1) {
		form[m[1]+m[2]] = m[3] + " " + m[4]
	}
	links, differ := tsStrictIDLine.FindAllStringSubmatch(string(b), -1), false
	for _, m := range links {
		rule, strict := form[m[1]+m[2]], form["K"+m[3]]
		if rule == "" || rule != strict {
			t.Errorf("%s%s (%s) has the strict ID %s (%s)", m[1], m[2], rule, m[3], strict)
		}
		if !strings.HasPrefix(rule, "word ") {
			t.Errorf("the pass-dependent rule %s%s (%s) has a strict ID", m[1], m[2], rule)
		}
		differ = differ || m[2] != m[3]
	}
	if len(links) != 2 {
		t.Errorf("%d strict IDs, want those of word and its twin", len(links))
	}
	if !differ {
		t.Error("every strict ID is the ID of its rule: the grammar tests no link")
	}
}
