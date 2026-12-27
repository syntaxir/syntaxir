package print_test

import (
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
