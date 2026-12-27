package print_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// frozenEdit is an edit of a session of frozenCases: [Start, End) in code points, replaced with Text.
type frozenEdit struct {
	Start int    `json:"start"`
	End   int    `json:"end"`
	Text  string `json:"text"`
}

// frozenCase is a grammar whose start rule is main, and a session of a Document of it: the text, parsed
// first, and the edits, with a parse after each.
type frozenCase struct {
	name, src, text string
	edits           []frozenEdit
	opts            common.GenOptions
}

// frozenCases reach each place of the library that ends the freshness of a node with a node of an earlier
// result, or build nodes of several shapes: the edits change a part that a rule reads after the results it
// reuses, so that its evaluation takes nodes of earlier trees.
var frozenCases = []frozenCase{
	// The value of the action is the value of a rule, which was final.
	{name: "action", src: `@start
rule main = item* $$
rule item = w:word [0-9]* ";" => $w
rule word = [a-z]+`, text: "ab12;cd34;", edits: []frozenEdit{{3, 4, "7"}, {0, 0, "x"}, {9, 10, ""}, {0, 1, ""}}},
	// The value of the action is a node inside the value of a rule, whose mark no rule ended. The first
	// parse takes the whole value, and the edit of the end of an item makes the next one take the node.
	{name: "action inside", src: `@start
rule main = item* $$
rule item = whole / inside
rule whole = w:word [0-9]* "!" => $w
rule inside = w:word [0-9]* ";" => $w[1]
rule word = "k" ([a-z] [a-z]) "m"?`, text: "kab12!kcdm34!", edits: []frozenEdit{{5, 6, ";"}, {0, 0, "kzz!"}, {16, 17, ";"}, {3, 4, ";"}}},
	{name: "action inside with source information", src: `@start
rule main = item* $$
rule item = whole / inside
rule whole = w:word [0-9]* "!" => $w
rule inside = w:word [0-9]* ";" => $w[1]
rule word = x:"k" y:([a-z] [a-z]) "m"?`, text: "kab12!kcdm34!", edits: []frozenEdit{{5, 6, ";"}, {0, 0, "kzz!"}, {16, 17, ";"}}, opts: common.GenOptions{SourceInfo: true}},
	// The value of a hidden rule is that of the rule it calls. A recursive one is called, not inlined.
	{name: "hidden rule", src: `@start
rule main = stmt* $$
rule stmt = _q "!" / _p
rule _p = _q
rule _q = -"<" _p -">" ";" / word ";"
rule word = [a-z]+`, text: "ab;!<cd;>;!ef;", edits: []frozenEdit{{3, 4, ""}, {9, 10, ""}, {0, 0, "q;!"}, {2, 3, ""}}},
	// A Document resumes the repetitions outside lookaheads as runs; those inside walk the runs of elements,
	// whose sites turn hot as each line looks ahead over the items of the lines after it.
	{name: "run sites", src: `@start
rule main = line* [!?] $$
rule line = &(l:item* "!") item / &(l:item* "?") item
rule item = w:word [,.] => $w
rule word = [a-z]+`, text: strings.Repeat("a,b.c,", 16) + "!", edits: []frozenEdit{{96, 97, "?"}, {0, 0, "z,"}, {98, 99, "!"}, {4, 5, "x"}}},
	// A scan site ends the freshness only of the characters that its own walk made, which no result holds yet.
	{name: "scan sites", src: `@start
rule main = line* $$
rule line = l:[a-z]* "!" / l:[a-z]* "?" / w:word [0-9]* ";"
rule word = [a-z]*`, text: strings.Repeat("abcdefgh", 12) + "1;" + strings.Repeat("xyz", 30) + "?", edits: []frozenEdit{{96, 97, "2"}, {97, 97, "3"}, {0, 1, ""}}},
	// The operator's value is that of the rule plus, and the action of its line returns it.
	{name: "operators", src: `@start
rule main = stmt* $$
rule stmt = expr ";"
rule expr = #operators { operand num; level { infix left plus => $op }; level { infix left "*" }; level { prefix "-" } }
rule plus = "+" " "
rule num = [0-9]+`, text: "1+ 2;3+ 4*5;-6*7;", edits: []frozenEdit{{3, 4, "8"}, {0, 0, "9;"}, {14, 15, "2"}, {0, 2, ""}}},
	{name: "node types", src: `type T = node[_]
type E = node[_]
@start
rule main = item* $$
rule item = whole / inside / joined / expr "."
rule whole T = w:word [0-9]* "!" => $w
rule inside T = w:word [0-9]* ";" => $w[1]
rule joined T = "<" p:pair [0-9]* ">" => $p
rule word = "k" ([a-z] [a-z])
rule pair T = word "=" word
rule expr E = #operators { operand num; level { infix left "+" } }
rule num E = "#" [0-9]`, text: "kab1!<kcc=kdd2>#1+#2.", edits: []frozenEdit{{4, 5, ";"}, {13, 14, "3"}, {0, 0, "kxx;"}, {23, 24, "4"}}},
	// The value of the second alternative is the value of word, which was final: settle, the conversion of
	// a typed rule and an operand line each take it as their own value.
	{name: "called rule", src: `@start
rule main = (item [0-9]* ";")* $$
rule item = word [0-9]* "!" / word
rule word = [a-z]+`, text: "ab12;cd34;", edits: []frozenEdit{{3, 4, "7"}, {0, 0, "x;"}, {7, 8, "5"}}},
	{name: "converted called rule", src: `type T = node[_]
@start
rule main = (item [0-9]* ";")* $$
rule item T = word [0-9]* "!" / word
rule word = [a-z]+`, text: "ab12;cd34;", edits: []frozenEdit{{3, 4, "7"}, {0, 0, "x;"}, {7, 8, "5"}}},
	{name: "operand line", src: `@start
rule main = (sum [0-9]* ";")* $$
rule sum = #operators { operand (word [0-9]* "!" / word); level { infix left "+" } }
rule word = [a-z]+`, text: "ab12;cd34;", edits: []frozenEdit{{3, 4, "7"}, {0, 0, "x;"}, {7, 8, "5"}}},
	// The nodes have fields of several names in several orders, whose layouts the results share.
	{name: "fields", src: `type P = { K string; V string }
type N = { Of node[_]; P P }
@start
rule main = (e:entry " "*)* $$
rule entry = x:"a" y:"b" / x:"a" z:"c" / y:"b" x:"a" / nested / pair / l:list
rule nested N = "(" w:word "," p:pair ")" => N{Of: $w, P: $p}
rule pair P = k:word "=" v:word => P{K: text($k), V: text($v)}
rule list = "[" (s:word ","?)* "]"
rule word = [a-z]+ #atomic`, text: "ab ac ba k=v (q,k=w) [x,y]", edits: []frozenEdit{{0, 0, "ac "}, {4, 5, "c"}, {14, 15, "q"}, {0, 0, "[a]"}}},
	{name: "fields with source information", src: `@start
rule main = (e:entry " "*)* $$
rule entry = x:"a" y:"b" / x:"a" z:"c" / y:"b" x:"a" / l:list
rule list = "[" (s:word ","?)* "]"
rule word = [a-z]+`, text: "ab ac ba [x,y]", edits: []frozenEdit{{0, 0, "ac "}, {4, 4, "c a"}, {0, 0, "[a]"}}, opts: common.GenOptions{SourceInfo: true}},
	// A repetition long enough for the Document to record its run and resume it.
	{name: "runs", src: `@start
rule main = item ("," item)* $$
rule item = w:name [0-9]* => $w[0]
rule name = [a-z]+`, text: strings.Repeat("ab,cd1,", 20) + "e", edits: []frozenEdit{{7, 7, "x,"}, {0, 0, "q,"}, {12, 13, "7"}, {60, 60, "z"}}},
	{name: "left recursion", src: `@start
rule main = x* e $$
rule x = "x"
rule e = l:e "+" r:n / n
rule n = [0-9]+`, text: "1+2+3", edits: []frozenEdit{{0, 0, "x"}, {6, 6, "+4"}, {0, 1, ""}}},
	{name: "recovery", src: `@start
rule main = stmt* $$
rule stmt = (n:name "=" num ";") #recover(skip=[^;]+ ";")
rule name = [a-z]+
rule num = [0-9]+`, text: "a=1;b=?;c=3;", edits: []frozenEdit{{0, 0, "x"}, {6, 7, "2"}, {0, 1, ""}}},
}

// frozenScript runs the session C with the host treating the results in each of the ways of modes, and
// prints the transcript of each: what every parse of the Document returned, its statistics, its compute
// units, the least memory limit it completes under, its typed value and the number of nodes it shares
// with the results before it, then the results of a parse and a recognition from scratch. The ways are:
// nothing (plain); every node frozen (nodes); everything that a result leads to frozen, through every
// property (deep); and that after a read of the fields of every node (read). At the end the results
// must be what they were when they were returned.
const frozenScript = `import * as P from "./parser.ts";
const c = SESSION as { text: string; edits: { start: number; end: number; text: string }[] };
type Mode = "plain" | "nodes" | "deep" | "read";
const each = (v: any, f: (n: any) => void, seen = new Set<any>()): void => {
  if (v === null || typeof v !== "object" || seen.has(v)) return;
  seen.add(v);
  if (v instanceof P.Node) {
    f(v);
    for (const k of v.children) each(k, f, seen);
    for (const k of (v as any).vals) each(k, f, seen);
    each((v as any).box, f, seen);
  } else for (const k of Object.values(v)) each(k, f, seen);
};
const deep = (v: any, seen: Set<any>): void => {
  if (v === null || (typeof v !== "object" && typeof v !== "function") || seen.has(v)) return;
  seen.add(v);
  for (const k of Reflect.ownKeys(v)) deep(v[k], seen);
  if (v instanceof Map) for (const [k, x] of v) { deep(k, seen); deep(x, seen); }
  Object.freeze(v);
};
const treat = (v: any, mode: Mode): void => {
  if (mode === "read") each(v, n => { n.fields; });
  if (mode === "nodes") each(v, n => { Object.freeze(n); });
  if (mode === "deep" || mode === "read") deep(v, new Set());
};
// dump writes all that a value shows its reader, through the public properties of its nodes.
const dump = (v: any): string => JSON.stringify(v, function (this: any, k: string): unknown {
  const x = this[k];
  if (typeof x === "bigint") return String(x);
  if (!(x instanceof P.Node)) return x;
  if (x.fields.length !== x.fields.length || dump0(x.fields) !== dump0(x.fields)) throw new Error("two reads of fields differ");
  for (const f of x.fields) if (x.field(f.name) !== f.value) throw new Error("the record of " + f.name + " holds another value than the node");
  return { type: x.type, rule: x.rule, at: [x.start, x.end], text: x.text, terminal: x.isTerminal(), children: x.children, fields: x.fields.map(f => ({ name: f.name, value: f.value })), shown: String(x) };
});
const dump0 = (fs: readonly P.NodeField[]): string => fs.map(f => f.name).join();
const made = (): P.Document => {
  const r = P.createDocument(c.text, { expectations: true });
  if (r.document === null) throw r.error;
  return r.document;
};
// replay returns the Document of the session before the parse k, whose results the host treated.
const replay = (k: number, mode: Mode): P.Document => {
  const d = made();
  for (let i = 0; i < k; i++) {
    treat(d.parse().node, mode);
    const e = c.edits[i]!;
    d.edit(e.start, e.end, e.text);
  }
  return d;
};
const least = (k: number, mode: Mode, want: string): number => {
  let lo = 0, hi = 1 << 24;
  while (hi - lo > 1) {
    const mid = (lo + hi) >> 1;
    const e = replay(k, mode).parse({ limits: { memory: mid } }).error;
    if (e instanceof P.ParseInterruptionError && e.kind === "memory-limit") lo = mid;
    else if (String(e) === want) hi = mid;
    else throw new Error("under the memory limit " + mid + ": " + String(e) + ", want " + want);
  }
  return hi;
};
const session = (mode: Mode): string[] => {
  const out: string[] = [];
  const d = made();
  const kept: { v: any; was: string }[] = [];
  const nodes = new Set<any>();
  const keep = (v: any): void => {
    treat(v, mode);
    kept.push({ v, was: dump(v) });
  };
  for (let k = 0; k <= c.edits.length; k++) {
    const report = { units: 0, strictUnits: 0, recoveryUnits: 0 };
    const r = d.parse({ computeReport: report });
    const s = d.stats();
    let shared = 0;
    each(r.node, n => { if (nodes.has(n)) shared++; });
    each(r.node, n => { nodes.add(n); });
    out.push(JSON.stringify({ text: d.text(), json: P.marshal(r.node), error: r.error === null ? "" : r.error.message }));
    keep(r.node);
    if (mode === "deep") deep(r.error, new Set());
    out.push("result " + dump(r.node), "counts " + [s.evaluated, s.reused, report.units, shared, least(k, mode, String(r.error))].join(" "));
    const typed = d.parseValue();
    keep(typed.value);
    out.push("typed " + dump(typed.value) + " " + String(typed.error));
    const scratch = P.parse(d.text());
    keep(scratch.node);
    out.push("scratch " + dump(scratch.node) + " " + String(scratch.error) + " " + String(P.recognize(d.text())));
    const e = c.edits[k];
    if (e !== undefined && d.edit(e.start, e.end, e.text) !== null) throw new Error("edit rejected");
  }
  for (const { v, was } of kept) if (dump(v) !== was) throw new Error("a later parse changed a result: " + was + " is now " + dump(v));
  return out;
};
const run = (mode: Mode): string[] => {
  try {
    return session(mode);
  } catch (e) {
    return ["threw " + String(e)];
  }
};
console.log(JSON.stringify({ plain: run("plain"), nodes: run("nodes"), deep: run("deep"), read: run("read") }));
`

// frozenModes are the ways of frozenScript that freeze.
var frozenModes = []string{"nodes", "deep", "read"}

// frozenBundle returns a generator of bundles of generate changed by mutate, if that is not nil. A text
// that a mutant replaces occurs in the bundle.
func frozenBundle(generate func(*ast.Grammar, common.GenOptions) ([]byte, error), m *frozenMutant) func(*ast.Grammar, common.GenOptions) ([]byte, error) {
	return func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
		b, err := generate(g, opts)
		if err != nil || m == nil {
			return b, err
		}
		if n := strings.Count(string(b), m.old); n != 1 {
			return nil, fmt.Errorf("the generated code has %d copies of %q, want 1", n, m.old)
		}
		return []byte(strings.Replace(string(b), m.old, m.new, 1)), nil
	}
}

// frozenDifference compares the transcripts of the ways that freeze with the plain one, and returns the
// first difference, or "".
func frozenDifference(got map[string][]string) string {
	plain := got["plain"]
	if len(plain) == 1 {
		return "plain: " + plain[0]
	}
	for _, mode := range frozenModes {
		for i, line := range got[mode] {
			if i >= len(plain) || line != plain[i] {
				want := "no line"
				if i < len(plain) {
					want = plain[i]
				}
				at := codegentest.DiffAt(line, want)
				return fmt.Sprintf("%s, line %d:\n frozen %s\n plain  %s", mode, i, codegentest.Clip(line, at), codegentest.Clip(want, at))
			}
		}
		if len(got[mode]) != len(plain) {
			return fmt.Sprintf("%s: %d lines, want %d", mode, len(got[mode]), len(plain))
		}
	}
	return ""
}

// frozenSession runs the session of c on the code that m changes, if it is not nil, and returns the first
// difference between the ways of frozenScript or from the engine, or "".
func frozenSession(t *testing.T, c frozenCase, m *frozenMutant) string {
	t.Helper()
	g, err := parseTest(c.src)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(struct {
		Text  string       `json:"text"`
		Edits []frozenEdit `json:"edits"`
	}{c.text, c.edits})
	if err != nil {
		t.Fatal(err)
	}
	opts := c.opts
	opts.Start, opts.Document, opts.Types, opts.Recognize = "main", true, true, true
	out := codegentest.RunTSGrammarScriptBundle(t, g, strings.Replace(frozenScript, "SESSION", string(data), 1), opts, frozenBundle(codegentest.GenerateTSBundle, m))
	var got map[string][]string
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v: %s", err, codegentest.Clip(out, 0))
	}
	if d := frozenDifference(got); d != "" {
		return d
	}
	ref := referenceProgram(t, c.src, check.Options{SourceInfo: c.opts.SourceInfo})
	parses := 0
	for _, line := range got["plain"] {
		if !strings.HasPrefix(line, "{") {
			continue
		}
		parses++
		var r struct{ Text, JSON, Error string }
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatal(err)
		}
		n, err := ref(r.Text, false, false, 0, nil)
		var b strings.Builder
		if err := n.WriteJSON(&b); err != nil {
			t.Fatal(err)
		}
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		if r.JSON != b.String() || r.Error != msg {
			at := codegentest.DiffAt(r.JSON, b.String())
			return fmt.Sprintf("the result of %q\n generated %s %s\n engine    %s %s", codegentest.Clip(r.Text, 0), codegentest.Clip(r.JSON, at), r.Error, codegentest.Clip(b.String(), at), msg)
		}
	}
	if parses != len(c.edits)+1 {
		t.Fatalf("%d parses, want %d", parses, len(c.edits)+1)
	}
	return ""
}

// frozenMutant is a change of the generated code, one text for another, that the case named by one of
// cases must notice.
type frozenMutant struct {
	name, old, new string
	cases          []string
}

// frozenMutants take from the library, one each, what keeps a node that a host holds from being written.
var frozenMutants = []frozenMutant{
	{"the end of freshness writes a final node", "  if (n.fresh === era) n.fresh = null;\n", "  n.fresh = null;\n",
		[]string{"action", "hidden rule", "run sites", "operators"}},
	{"the end of freshness writes a node of an earlier era", "  if (n.fresh === era) n.fresh = null;\n", "  if (n.fresh !== null) n.fresh = null;\n",
		[]string{"action inside", "action inside with source information", "node types"}},
	{"the end of a rule writes a final node", "    if (isFresh(v)) {\n      if (this.sourceInfo && v.rule === \"\") {", "    if (true) {\n      if (this.sourceInfo && v.rule === \"\") {",
		[]string{"called rule"}},
	{"a conversion changes a final node", "v !== null && isFresh(v) && convertOwned", "v !== null && convertOwned",
		[]string{"converted called rule"}},
	{"the end of a line writes a final node", "    if (v !== null && isFresh(v)) {\n      if (this.sourceInfo", "    if (v !== null) {\n      if (this.sourceInfo",
		[]string{"operand line"}},
	{"a parse goes on with the era before it", "  const outer = era;\n  era = {};\n  try {\n    // Made inside", "  const outer = era;\n  try {\n    // Made inside",
		[]string{"action inside"}},
	{"the first read of fields writes a frozen node", "      if (!Object.isFrozen(this)) this.cache = c;\n", "      this.cache = c;\n",
		[]string{"fields"}},
	{"a layout holds its last extension", "  links.last = n;\n", "  links.last = n;\n  (l as { last?: FieldLayout }).last = n;\n",
		[]string{"scan sites", "fields", "fields with source information"}},
	{"a move writes the nodes of the result before", "Object.assign(Object.create(Object.getPrototypeOf(k)), k)", "k",
		[]string{"action", "runs"}},
}

// TestTSFrozenNodes checks that a host may freeze the results of the parses of a TypeScript parser: the
// parses of a Document, from scratch and of a recognition after them neither throw nor give another tree,
// error, typed value, count of units, count of memory or sharing of nodes than without the freeze, and give
// the results of the engine. As a negative control, the library without each of the rules that keep it from
// writing a node that the host holds fails.
func TestTSFrozenNodes(t *testing.T) {
	t.Parallel()
	byName := map[string]frozenCase{}
	for _, c := range frozenCases {
		byName[c.name] = c
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if d := frozenSession(t, c, nil); d != "" {
				t.Error(d)
			}
		})
	}
	for _, m := range frozenMutants {
		for _, name := range m.cases {
			c, ok := byName[name]
			if !ok {
				t.Fatalf("no case %q", name)
			}
			t.Run(m.name+"/"+name, func(t *testing.T) {
				t.Parallel()
				if frozenSession(t, c, &m) == "" {
					t.Error("the mutant goes unnoticed")
				}
			})
		}
	}
}

// frozenStreamScript feeds the input to a stream byte by byte, once without a change of the elements and
// once freezing all that each element leads to as soon as a feed returns it, and prints the elements, the
// error and the units of each. Before each feed it parses OTHER from scratch, which must not end the
// freshness of the nodes that the stream is making.
const frozenStreamScript = `import * as P from "./parser.ts";
const deep = (v: any, seen: Set<any>): void => {
  if (v === null || (typeof v !== "object" && typeof v !== "function") || seen.has(v)) return;
  seen.add(v);
  for (const k of Reflect.ownKeys(v)) deep(v[k], seen);
  Object.freeze(v);
};
const show = (n: P.Node | null): string => n === null ? "null" : P.marshal(n) + JSON.stringify(n.fields);
const run = (freeze: boolean): string[] => {
  const out: string[] = [];
  try {
    const report = { units: 0, strictUnits: 0, recoveryUnits: 0 };
    const { stream, error } = P.createStream({ computeReport: report, expectations: true });
    if (stream === null) throw error;
    const kept: { n: P.Node | null; was: string }[] = [];
    const bytes = new TextEncoder().encode(INPUT);
    for (let i = 0; i <= bytes.length; i++) {
      P.parse(OTHER);
      const r = stream.feed(bytes.subarray(i, i + 1), i === bytes.length);
      for (const n of r.elements) {
        out.push(P.marshal(n));
        if (freeze) deep(n, new Set());
        kept.push({ n, was: show(n) });
      }
      if (r.error !== null) out.push("error " + r.error.message);
    }
    for (const { n, was } of kept) {
      if (show(n) !== was) throw new Error("the stream changed an element that it had delivered: " + was + " is now " + show(n));
    }
    out.push("units " + report.units);
  } catch (e) {
    out.push("threw " + String(e));
  }
  return out;
};
console.log(JSON.stringify({ plain: run(false), frozen: run(true) }));
`

// frozenStreamGrammar has elements that hold a node of the input after them: ahead looks at the word that
// the next item looks at again, whose value taken from it is a node inside the memoized word. An
// operator is matched before the feed that brings its right operand, and its capture is set on it after.
const frozenStreamGrammar = `@start
rule main = item* #stream $$
rule item = ahead / taken / sum ","
rule ahead = "#" &(n:word)
rule taken = &(v:inside) word ";"
rule inside = w:word ";" => $w[1]
rule sum = #operators { operand num; level { infix left "+" m:[a-z] } }
rule num = [0-9]
rule word = "k" ([a-z] [a-z]) / "<" word ">"
`

// frozenStreamMutants take from the library, one each, what keeps the eras of a stream.
var frozenStreamMutants = []frozenMutant{
	{name: "a delivery goes on with the era before it", old: "    era = {};\n    this.delivered", new: "    this.delivered"},
	{name: "a feed begins a new era", old: "    const outer = era;\n    era = this.p.era;\n", new: "    const outer = era;\n    era = {};\n"},
	{name: "a feed goes on with the era around it", old: "    const outer = era;\n    era = this.p.era;\n", new: "    const outer = era;\n"},
	{name: "a feed forgets the era that it ends in", old: "      this.p.era = era;\n", new: ""},
}

// TestTSFrozenStreamElements checks that a host may freeze the elements that a stream delivers while the
// stream goes on, which can reach their nodes again through what a lookahead memoized: the stream neither
// throws nor changes an element, and delivers the elements of the engine. Other parses run between its feeds.
// As a negative control, a library that ends the eras of a stream otherwise fails.
func TestTSFrozenStreamElements(t *testing.T) {
	t.Parallel()
	const in = "#kab;1+a2+b3,#kcd;kef;4+c5,"
	g, err := parseTest(frozenStreamGrammar)
	if err != nil {
		t.Fatal(err)
	}
	want := engineStream(compileBare(t, frozenStreamGrammar, check.Options{}), in, input.CodePoints, streamOptions{})
	lines := append(append([]string{}, want.Elements...), fmt.Sprint("units ", want.Units))
	if want.Error != "" {
		t.Fatal(want.Error)
	}
	script := strings.NewReplacer("INPUT", fmt.Sprintf("%q", in), "OTHER", `"kab;"`).Replace(frozenStreamScript)
	run := func(t *testing.T, m *frozenMutant) string {
		t.Helper()
		out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main", Expectations: true}, frozenBundle(codegentest.GenerateTSStreamBundle, m))
		var got struct{ Plain, Frozen []string }
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		if a, b := strings.Join(got.Plain, "\n"), strings.Join(lines, "\n"); a != b {
			return "plain:\n" + a + "\nengine:\n" + b
		}
		if a, b := strings.Join(got.Frozen, "\n"), strings.Join(got.Plain, "\n"); a != b {
			return "frozen:\n" + a + "\nplain:\n" + b
		}
		return ""
	}
	if d := run(t, nil); d != "" {
		t.Fatal(d)
	}
	for _, m := range frozenStreamMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			if run(t, &m) == "" {
				t.Error("the mutant goes unnoticed")
			}
		})
	}
}

// nestedParseScript parses INPUT with a signal whose getter runs WORK, another parse or the feed of a stream,
// and prints the result, that of the same parse without the signal, and how often the getter ran.
const nestedParseScript = `import * as P from "./parser.ts";
const text = INPUT;
const { stream, error } = P.createStream();
if (stream === null) throw error;
let ran = 0;
const signal = { get aborted(): boolean { ran++; WORK; return false; } };
const show = (o: P.ParseOptions): string => {
  const r = P.parseWithOptions(text, o);
  return P.marshal(r.node) + String(r.error);
};
console.log(JSON.stringify({ alone: show({}), nested: show({ signal }), ran }));
`

// TestTSParseInsideParse checks that a parse, or the feed of a stream, that host code runs inside a parse leaves
// the nodes that the outer parse is making fresh: the captures of an operator still go to its own node. As a
// negative control, a library that leaves the inner era in place fails.
func TestTSParseInsideParse(t *testing.T) {
	t.Parallel()
	g, err := parseTest(frozenStreamGrammar)
	if err != nil {
		t.Fatal(err)
	}
	in := fmt.Sprintf("%q", "1"+strings.Repeat("+a2", 20000)+",")
	for _, c := range []struct {
		name, work string
		mutant     frozenMutant
	}{
		{"parse", `P.parse("kab;")`, frozenMutant{old: "    era = outer;\n    p?.observation", new: "    p?.observation"}},
		{"feed", `stream.feed(new TextEncoder().encode("kab;"), false)`, frozenMutant{old: "      this.p.era = era;\n      era = outer;\n", new: "      this.p.era = era;\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			script := strings.NewReplacer("INPUT", in, "WORK", c.work).Replace(nestedParseScript)
			for _, m := range []*frozenMutant{nil, &c.mutant} {
				out := codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, frozenBundle(codegentest.GenerateTSStreamBundle, m))
				var got struct {
					Alone, Nested string
					Ran           int
				}
				if err := json.Unmarshal([]byte(out), &got); err != nil {
					t.Fatalf("%v: %s", err, codegentest.Clip(out, 0))
				}
				if got.Ran < 10 || !strings.HasSuffix(got.Alone, "null") {
					t.Fatalf("the inner work ran %d times in %s", got.Ran, codegentest.Clip(got.Alone, 0))
				}
				if same := got.Alone == got.Nested; same != (m == nil) {
					t.Errorf("mutant %v: the same result is %v", m != nil, same)
				}
			}
		})
	}
}
