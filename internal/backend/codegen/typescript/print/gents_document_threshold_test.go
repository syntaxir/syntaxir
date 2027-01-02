package print_test

import (
	"encoding/json"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// thresholdKeyGrammar calls the threshold rule u, which reads the string s, twice at one position in
// each line, under the bindings that the first character of the line selects: "e" binds s in each
// alternative to a string of the same content, "s" binds it once before the alternatives, and "d"
// binds a string under which u fails in the first alternative and the one under which it matches in
// the second. "t" binds the text of the line's head to s, so that a text of distinct heads binds
// distinct strings.
const thresholdKeyGrammar = "var s string\n@start\nrule main = line* $$\n" +
	"rule line = \"e\" eq / \"s\" same / \"d\" diff / \"t\" table\n" +
	"rule eq = h:head { s := text($h) + \"x\" } u \"!\" / h:head { s := text($h) + \"x\" } u \"\\n\"\n" +
	"rule same = h:head { s := text($h) + \"x\" } (u \"!\" / u \"\\n\")\n" +
	"rule diff = h:head { s := text($h) + \"y\" } u \"!\" / h:head { s := text($h) + \"x\" } u \"\\n\"\n" +
	"rule table = h:word { s := text($h) } \";\" u? \"\\n\"\n" +
	"rule head = \"a\"* #atomic\nrule word = [a-z0-9]* #atomic\n" +
	"rule u = { s == \"aax\" } (\"b\" @error(\"a b\"))*\n"

// TestTSDocumentThresholdKeysHoldAssignments checks the key of a threshold rule in a generated
// TypeScript Document, which is that of every rule that only a Document memoizes: a call under a
// string that another assignment bound is a miss, whether the string equals the one of an entry or
// not, so the parse evaluates the rule once more for each line than the parse that binds the string
// once; the tree is that of a parse from scratch; and the Memory count of the parse and of the next
// one holds no strings for the keys. As a negative control, a library whose key holds the values
// evaluates what the parse that binds the string once does.
func TestTSDocumentThresholdKeysHoldAssignments(t *testing.T) {
	g, err := parser.Parse(thresholdKeyGrammar)
	if err != nil {
		t.Fatal(err)
	}
	script := `import { createDocument, marshal } from "./parser.ts";
const lines = 200, width = 400;
const out: Record<string, number | boolean> = {};
for (const k of ["e", "s", "d"]) {
  const text = (k + "aab\n").repeat(lines);
  const d = createDocument(text).document;
  const a = d.parse();
  const f = createDocument(text).document.parse();
  if (a.error !== null) throw a.error;
  out[k] = d.stats().evaluated;
  out[k + "Same"] = marshal(a.node) === marshal(f.node);
}
// least returns the least Memory limits under which the first and the second parse of a Document of
// text complete.
const least = (text: string): [number, number] => {
  const ok = (memory: number, second: boolean): boolean => {
    const d = createDocument(text).document;
    if (second && d.parse().error !== null) throw new Error("first parse");
    return d.parse({ limits: { memory } }).error === null;
  };
  const search = (second: boolean): number => {
    let lo = 1, hi = 2 ** 30;
    if (ok(lo, second) || !ok(hi, second)) throw new Error("range");
    while (hi - lo > 1) {
      const mid = Math.floor((lo + hi) / 2);
      if (ok(mid, second)) hi = mid; else lo = mid;
    }
    return hi;
  };
  return [search(false), search(true)];
};
let distinct = "", equal = "";
for (let i = 0; i < lines; i++) {
  distinct += "t" + "a".repeat(width - 4) + String(i).padStart(4, "0") + ";\n";
  equal += "t" + "a".repeat(width) + ";\n";
}
const [d1, d2] = least(distinct), [e1, e2] = least(equal);
out.first = d1 - e1 < (lines - 1) * width;
out.second = d2 - e2 < (lines - 1) * width;
console.log(JSON.stringify(out));
`
	run := func(mutate func(string) string) map[string]any {
		got := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main", Document: true}, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
			code, err := codegentest.GenerateTSBundle(g, opts)
			if err != nil || mutate == nil {
				return code, err
			}
			return []byte(mutate(string(code))), nil
		})
		var out map[string]any
		if err := json.Unmarshal([]byte(got), &out); err != nil {
			t.Fatalf("the script printed %q: %v", got, err)
		}
		return out
	}
	const lines = 200
	out := run(nil)
	e, s, d := out["e"].(float64), out["s"].(float64), out["d"].(float64)
	if e != s+lines {
		t.Errorf("%v evaluations where each alternative binds an equal string, %v where one assignment binds it: want %d more", e, s, lines)
	}
	if d != s+lines {
		t.Errorf("%v evaluations where the alternatives bind different strings, %v where one assignment binds the string: want %d more", d, s, lines)
	}
	for _, k := range []string{"eSame", "sSame", "dSame"} {
		if out[k] != true {
			t.Errorf("%s: the Document parse returns a different tree than the parse from scratch", k)
		}
	}
	if out["first"] != true {
		t.Errorf("the Memory count of the parse holds the strings of the keys")
	}
	if out["second"] != true {
		t.Errorf("the Memory count that the next parse starts with holds the strings of the keys")
	}
	const old = "  override memoKey(r: Rule): Binding[] | null {\n"
	mut := run(func(src string) string {
		if strings.Count(src, old) != 1 {
			t.Fatalf("the library has %d copies of %q, want 1", strings.Count(src, old), old)
		}
		return strings.Replace(src, old, old+"    return super.memoKey(r);\n", 1)
	})
	if me := mut["e"].(float64); me != s {
		t.Errorf("the library whose keys hold the values evaluates %v rules under equal strings: want %v, those under one assignment", me, s)
	}
}
