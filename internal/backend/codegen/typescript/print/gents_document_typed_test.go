package print_test

import (
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/bench/inputs"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// typedDocumentWorkload is a grammar of the typed workloads with a text of it to edit.
type typedDocumentWorkload struct {
	name, path, text string
}

// typedDocumentWorkloads are the typed workloads of the benchmarks (bench/generate.go), each with a
// small text of the benchmark inputs, and a grammar whose values share nodes.
func typedDocumentWorkloads() []typedDocumentWorkload {
	return []typedDocumentWorkload{
		{"json", "testdata/grammars/json/json.sxir", inputs.JSONInput(300)},
		{"csv", "testdata/grammars/csv/csv.sxir", inputs.CSVInput(6)},
		{"xml", "testdata/grammars/xml/xml.sxir", inputs.XMLInput(300)},
		{"calc", "examples/calculator/calc.sxir", inputs.ArithInput(6)},
		{"calclr", "examples/calculator/calc_lr.sxir", inputs.ArithInput(6)},
		{"minilang", "examples/minilang/minilang.sxir", inputs.MinilangInput(2, 5)},
		{"outline", "examples/outline/outline.sxir", inputs.OutlineInput(12)},
		{"actionspred", "bench/grammars/actions/pred.sxir", inputs.ActionsInput(5)},
		{"actionsheavy", "bench/grammars/actions/heavy.sxir", inputs.ActionsInput(5)},
		{"shared", "", typedSharingText},
	}
}

// typedSharingGrammar holds one capture twice in a struct, so that its typed values share objects.
const typedSharingGrammar = `type Item = node[string]
type Pair = { A Item; B Item; C Item; N int }
type Pairs = { Ps []Pair }

@start
rule main Pairs = ps:pair* $$ => Pairs{Ps: $ps.Value}

rule pair Pair = x:item "," y:item ";" => Pair{A: $x, B: $x, C: $y, N: len(text($x))}

rule item Item = w:[a-z]+ #atomic => $w
`

const typedSharingText = "ab,x;cde,yz;f,g;gh,ijk;"

// typedDocumentEdit is an edit of a Document in the position unit of its case.
type typedDocumentEdit struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Text  string `json:"text"`
}

// typedDocumentCase is a text and the edits of one Document of it.
type typedDocumentCase struct {
	Text  string              `json:"text"`
	Bytes bool                `json:"bytes"`
	Edits []typedDocumentEdit `json:"edits"`
}

// typedDocumentEdits returns n seeded random edits of text: each replaces up to three characters
// with up to six characters taken from the text, and about half of them are undone by the edit that
// follows, so that most texts parse. Positions are in bytes or in code points.
func typedDocumentEdits(rng *rand.Rand, text string, bytes bool, n int) []typedDocumentEdit {
	rs := []rune(text)
	pos := func(rs []rune, i int) int {
		if bytes {
			return len(string(rs[:i]))
		}
		return i
	}
	var out []typedDocumentEdit
	for len(out) < n {
		i := rng.Intn(len(rs) + 1)
		j := min(len(rs), i+rng.Intn(4))
		k := rng.Intn(len(rs) + 1)
		repl := rs[k:min(len(rs), k+rng.Intn(7))]
		removed := string(rs[i:j])
		out = append(out, typedDocumentEdit{pos(rs, i), pos(rs, j), string(repl)})
		next := append(append(append([]rune{}, rs[:i]...), repl...), rs[j:]...)
		if rng.Intn(2) == 0 && len(out) < n {
			out = append(out, typedDocumentEdit{pos(next, i), pos(next, i+len(repl)), removed})
			continue
		}
		rs = next
	}
	return out
}

// typedDocumentScript checks each typed Document parse of the cases against a fresh parseValue of
// its text: equal JSON, equal error and equal sharing of objects. A twin Document that parses with
// parse after the same edits must count the same units and statistics. Each result, left unread
// until after the next parse, must still give the value of its text then. It prints "ok" and the
// number of parses, or the first difference.
const typedDocumentScript = `import { createDocument, parseValue, Bytes, CodePoints } from "./parser.ts";
const cases = CASES;
// shape is the JSON of v with each object or array that occurs again written as a reference to its
// first occurrence, so that two values have the same shape exactly when they are equal and share
// the same objects.
const shape = (v) => {
  const seen = new Map();
  const walk = (x) => {
    if (x === null || typeof x !== "object") return typeof x === "bigint" ? { big: String(x) } : x;
    if (seen.has(x)) return { ref: seen.get(x) };
    seen.set(x, seen.size);
    if (Array.isArray(x)) return x.map(walk);
    const o = {};
    for (const k of Object.keys(x)) o[k] = walk(x[k]);
    return o;
  };
  return JSON.stringify(walk(v));
};
const decode = (b) => new TextDecoder().decode(b);
let parses = 0;
const fail = (msg) => { console.log(msg); process.exit(0); };
for (const c of cases) {
  const unit = c.bytes ? Bytes : CodePoints;
  const typed = createDocument(c.text, { unit }).document;
  const plain = createDocument(c.text, { unit }).document;
  let prev = null, prevWant = null;
  for (const e of [null, ...c.edits]) {
    if (e !== null) {
      const err1 = typed.edit(e.start, e.end, e.text), err2 = plain.edit(e.start, e.end, e.text);
      if (err1 !== null || err2 !== null) fail("edit " + JSON.stringify(e) + ": " + err1 + " " + err2);
    }
    const text = decode(typed.bytes());
    const ru = { units: 0 }, pu = { units: 0 };
    const r = typed.parseValue({ computeReport: ru });
    const p = plain.parse({ computeReport: pu });
    parses++;
    if (ru.units !== pu.units) fail("units: parseValue " + ru.units + ", parse " + pu.units);
    const rs = JSON.stringify(typed.stats()), ps = JSON.stringify(plain.stats());
    if (rs !== ps) fail("stats: parseValue " + rs + ", parse " + ps);
    if (String(r.error) !== String(p.error)) fail("error: parseValue " + r.error + ", parse " + p.error);
    if (prev !== null && shape(prev.value) !== prevWant) fail("an earlier result changed:\n" + shape(prev.value) + "\n" + prevWant);
    const fresh = parseValue(text, unit);
    if (String(r.error) !== String(fresh.error)) fail("error: Document " + r.error + ", fresh " + fresh.error);
    prev = r;
    prevWant = shape(fresh.value);
    if (e === null || parses % 2 === 0) {
      // Read now; otherwise only after the next parse, as an earlier result.
      const got = shape(r.value);
      if (got !== prevWant) fail("text " + JSON.stringify(text) + ":\n got " + got + "\nwant " + prevWant);
    }
  }
}
console.log("ok " + parses);
`

// TestTSTypedDocumentMatchesParseValue edits typed Documents of every typed workload at random, in
// both units, and requires each parseValue to give what a fresh parseValue of the text gives, with
// the same sharing of objects, also when the result is read only after later parses, and to count
// the units and the statistics of parse. As a negative control, a reader that does not keep one
// value for each node, or that drops a field, must fail.
func TestTSTypedDocumentMatchesParseValue(t *testing.T) {
	rng := rand.New(rand.NewSource(82))
	for _, w := range typedDocumentWorkloads() {
		t.Run(w.name, func(t *testing.T) {
			src := typedSharingGrammar
			if w.path != "" {
				data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", w.path))
				if err != nil {
					t.Fatal(err)
				}
				src = string(data)
			}
			g, err := parser.Parse(src)
			if err != nil {
				t.Fatal(err)
			}
			var cases []typedDocumentCase
			for _, bytes := range []bool{false, true} {
				cases = append(cases, typedDocumentCase{Text: w.text, Bytes: bytes, Edits: typedDocumentEdits(rng, w.text, bytes, 24)})
			}
			data, err := json.Marshal(cases)
			if err != nil {
				t.Fatal(err)
			}
			script := strings.Replace(typedDocumentScript, "CASES", string(data), 1)
			opts := common.GenOptions{Document: true, Types: true}
			run := func(mutate func(string) string) string {
				return strings.TrimSpace(codegentest.RunTSGrammarScriptBundle(t, g, script, opts, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
					code, err := codegentest.GenerateTSBundle(g, opts)
					if err != nil || mutate == nil {
						return code, err
					}
					return []byte(mutate(string(code))), nil
				}))
			}
			if out := run(nil); !strings.HasPrefix(out, "ok ") {
				t.Fatal(codegentest.Clip(out, 0))
			}
			if w.name != "shared" {
				return
			}
			for _, m := range typedDocumentMutants {
				out := run(func(src string) string {
					if strings.Count(src, m.old) != 1 {
						t.Fatalf("mutant %q: the parser has %d copies of %q, want 1", m.name, strings.Count(src, m.old), m.old)
					}
					return strings.Replace(src, m.old, m.new, 1)
				})
				if strings.HasPrefix(out, "ok ") {
					t.Errorf("mutant %q passes", m.name)
				}
			}
		})
	}
}

// typedDocumentMutants break the lazy typed values of a Document (LazyValues).
var typedDocumentMutants = []struct{ name, old, new string }{
	// Each read makes a new value: a node that two fields hold gives two objects.
	{"no identity", "this.cache.set(v, reps);\n      }\n      if (reps.has(id)) return reps.get(id);", "this.cache.set(v, reps);\n      }"},
	// A field read lazily is read from the wrong field.
	{"lazy field misread", "this.value(fieldOf(k, f.name), f.repr)", "this.value(fieldOf(k, fs[0]!.name), f.repr)"},
}

// TestTSTypedDocumentLazy checks how the typed values of a Document are lazy: a field that holds a
// value other than a scalar is an own accessor until it is first read, which converts it once and
// leaves the data property that a fresh parseValue's object has, so that a second read gives the same
// object; an assignment before the first read replaces the accessor; and the keys and their order
// are those of the fresh object. As a negative control, an eager conversion and an accessor that
// does not keep its value must fail.
func TestTSTypedDocumentLazy(t *testing.T) {
	g, err := parser.Parse(typedSharingGrammar)
	if err != nil {
		t.Fatal(err)
	}
	script := `import { createDocument, parseValue } from "./parser.ts";
const fail = (msg) => { console.log(msg); process.exit(0); };
const text = "ab,x;cde,yz;";
const d = createDocument(text).document;
const v = d.parseValue().value;
const fresh = parseValue(text).value;
if (JSON.stringify(Object.keys(v)) !== JSON.stringify(Object.keys(fresh))) fail("keys " + Object.keys(v));
const before = Object.getOwnPropertyDescriptor(v, "Ps");
if (before.get === undefined || !before.enumerable || !before.configurable) fail("Ps is no lazy accessor");
const ps = v.Ps;
if (v.Ps !== ps) fail("a second read of Ps gives another value");
const after = Object.getOwnPropertyDescriptor(v, "Ps");
if (after.get !== undefined || !after.writable || !after.enumerable || !after.configurable) fail("Ps is no data property after its read");
const pair = ps[0];
if (Object.getOwnPropertyDescriptor(pair, "N").get !== undefined) fail("the scalar N is lazy");
if (pair.A !== pair.B) fail("the two fields of one node differ");
if (JSON.stringify(pair) !== JSON.stringify(fresh.Ps[0])) fail("pair " + JSON.stringify(pair));
if (Object.getOwnPropertySymbols(pair).some(s => Object.getOwnPropertyDescriptor(pair, s).enumerable)) fail("an enumerable hidden property");
if (JSON.stringify({ ...ps[1] }) !== JSON.stringify(fresh.Ps[1])) fail("spread " + JSON.stringify({ ...ps[1] }));
const w = d.parseValue().value;
w.Ps = 7;
if (w.Ps !== 7 || Object.getOwnPropertyDescriptor(w, "Ps").get !== undefined) fail("an assignment kept the accessor");
console.log("ok");
`
	opts := common.GenOptions{Document: true, Types: true}
	run := func(mutate func(string) string) string {
		return strings.TrimSpace(codegentest.RunTSGrammarScriptBundle(t, g, script, opts, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
			code, err := codegentest.GenerateTSBundle(g, opts)
			if err != nil || mutate == nil {
				return code, err
			}
			return []byte(mutate(string(code))), nil
		}))
	}
	if out := run(nil); out != "ok" {
		t.Fatal(out)
	}
	for _, m := range []struct{ name, old, new string }{
		{"eager", "r => lazyResult<", "r => astResult<"},
		{"accessor keeps nothing", "        lazyData(this, name, v);\n        return v;", "        return v;"},
	} {
		out := run(func(src string) string {
			if strings.Count(src, m.old) != 1 {
				t.Fatalf("mutant %q: the parser has %d copies of %q, want 1", m.name, strings.Count(src, m.old), m.old)
			}
			return strings.Replace(src, m.old, m.new, 1)
		})
		if out == "ok" {
			t.Errorf("mutant %q passes", m.name)
		}
	}
}
