package print_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// tsRunCharge parses a Document over random edits under a memory limit and prints the problems of the
// charges for its run records: what is charged, with what the Document retained of records at the start of
// a parse, must cover what it retains after it, and a first parse charges exactly that. The records are
// recounted by the size model of the library (DocumentMemo.retainedBytes).
const tsRunCharge = `
import * as p from "./parser.ts";

const arrayBytes = (n: number): number => n === 0 ? 32 : 48 + 8 * n;
const objectBytes = (k: number): number => 24 + 8 * k;
type Runs = Map<number, Map<number, { elems: object[] }>> | null;
// An entry of a map of positions takes 28 bytes, and each object what its own fields take.
const records = (d: p.Document): number => {
  let n = 0;
  for (const t of (d as unknown as { memo: { runs: Runs } }).memo.runs?.values() ?? []) {
    n += 28 * t.size;
    for (const r of t.values()) {
      n += objectBytes(Object.keys(r).length) + arrayBytes(r.elems.length);
      for (const el of r.elems) n += objectBytes(Object.keys(el).length);
    }
  }
  return n;
};
const g = globalThis as unknown as { runCharged: number };
let seed = 31;
const random = (n: number): number => { seed = (seed * 48271) % 2147483647; return seed % n; };
const items = (n: number): string => {
  let s = "";
  for (let k = 0; k < n; k++) s += random(2) === 0 ? "a;" : "b;";
  return s;
};
const group = (): string => {
  const [open, close] = [["(", ")"], ["(", "!)"], ["<", ".>"]][random(3)]!;
  return open + items(random(60)) + close;
};
const groups: string[] = [];
let junk = false;
// edit returns the next edit of a text of groups, or null for a parse without one: within a group, by a
// whole group, which moves the runs after it, and by a byte that no parse matches.
const edit = (): [number, number, string] | null => {
  if (junk) {
    junk = false;
    const n = groups.join("").length;
    return [n, n + 1, ""];
  }
  const i = random(groups.length);
  const at = groups.slice(0, i).join("").length;
  const kind = random(8);
  if (kind === 0) return null;
  if (kind === 1) {
    junk = true;
    const n = groups.join("").length;
    return [n, n, "?"];
  }
  if (kind === 2) {
    const added = group();
    groups.splice(i, 0, added);
    return [at, at, added];
  }
  const old = groups[i]!;
  if (kind === 3 && groups.length > 3) {
    groups.splice(i, 1);
    return [at, at + old.length, ""];
  }
  const tail = old.endsWith("!)") || old.endsWith(".>") ? 2 : 1;
  const n = (old.length - 1 - tail) / 2;
  const k = random(n + 1);
  const del = random(Math.min(4, n - k) + 1);
  const added = items(random(4));
  groups[i] = old.slice(0, 1 + 2 * k) + added + old.slice(1 + 2 * (k + del));
  return [at + 1 + 2 * k, at + 1 + 2 * (k + del), added];
};
const several = SEVERAL;
let flatItems = 100;
if (several) for (let i = 0; i < 6; i++) groups.push(group());
const { document: d, error } = p.createDocument(several ? groups.join("") : "a;".repeat(flatItems));
if (d === null) throw error;
const parse = (): void => {
  g.runCharged = 0;
  const r = d.parse({ limits: { memory: 2 ** 40 } });
  if ((r.error !== null) !== junk) throw r.error;
};
const bad: string[] = [];
parse();
// A run that takes over a record of the same parse charges the record again.
const first = records(d);
if (first === 0 || !(g.runCharged === first || several && g.runCharged > first && d.stats().resumedElements > 0)) {
  bad.push("first: " + g.runCharged + " charged, " + first + " retained, " + d.stats().resumedElements + " resumed");
}
let resumed = 0;
for (let step = 0; step < 300; step++) {
  const before = records(d);
  let ed: [number, number, string] | null;
  if (several) {
    ed = edit();
  } else {
    let i = random(flatItems + 1);
    let del = random(Math.min(4, flatItems - i) + 1);
    if (step % 20 === 19) { i = 0; del = flatItems; }
    let ins = random(4);
    if (flatItems - del + ins < 30) ins += 30;
    ed = [2 * i, 2 * (i + del), items(ins)];
    flatItems += ins - del;
  }
  if (ed !== null && d.edit(...ed) !== null) throw new Error("edit");
  parse();
  resumed += d.stats().resumedElements;
  if (before + g.runCharged < records(d)) bad.push("step " + step + ": " + before + " before, " + g.runCharged + " charged, " + records(d) + " after");
}
if (resumed === 0) bad.push("no run reused an element");
console.log(JSON.stringify(bad.slice(0, 5)));
`

// TestDocumentRunsChargedCoverRetained checks the charges of a generated TypeScript parser for the run
// records of a Document, for a repetition that builds a list, one that builds none and several repetitions,
// and that each term of the charge is needed. The parser counts what each of runAdd and runRecord adds to the memory count.
func TestDocumentRunsChargedCoverRetained(t *testing.T) {
	t.Parallel()
	replace := func(s, old, new string) string {
		if strings.Count(s, old) != 1 {
			t.Fatalf("the library does not contain %q once", old)
		}
		return strings.Replace(s, old, new, 1)
	}
	counted := func(s, head string) string {
		// Rename the method and wrap it in one that counts what it adds to the memory count.
		name, _, _ := strings.Cut(head, "(")
		return replace(s, "  "+head, "  "+name+"(...a: any[]): void {\n    const c = this.memControl!;\n    const m = c.mem;\n    (this."+name+"Counted as any)(...a);\n    (globalThis as any).runCharged += c.mem - m;\n  }\n  "+name+"Counted("+strings.TrimPrefix(head, name+"("))
	}
	const several = `@start
rule main = group* !.
rule group = "(" other+ ")" / "(" item* "!)" / "(" item* ")" / "<" loop ".>"
rule loop = &(item*) loop "+" / item*
rule item = [ab] ";"
rule other = "c" ";"
`
	for _, c := range []struct {
		name, grammar string
		several       bool
	}{
		{"list", "@start\nrule main = item* !.\nrule item = [ab] \";\"\n", false},
		{"no list", "@start\nrule main = item* !. => 1\nrule item = [ab] \";\"\n", false},
		{"several runs", several, true},
	} {
		g, err := parseTest(c.grammar)
		if err != nil {
			t.Fatal(err)
		}
		run := func(old, new string) []string {
			gen := func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
				b, err := codegentest.GenerateTSBundle(g, o)
				s := string(b)
				if old != "" {
					s = replace(s, old, new)
				}
				s = counted(s, "runAdd(r: RunState, after: boolean,")
				s = counted(s, "runRecord(r: RunState): void {")
				return []byte(s), err
			}
			out := codegentest.RunTSGrammarScriptBundle(t, g, strings.Replace(tsRunCharge, "SEVERAL", strconv.FormatBool(c.several), 1), common.GenOptions{Start: "main", Document: true}, gen)
			var bad []string
			if err := json.Unmarshal([]byte(out), &bad); err != nil {
				t.Fatalf("output %q: %v", out, err)
			}
			return bad
		}
		if bad := run("", ""); len(bad) != 0 {
			t.Errorf("%s: %v", c.name, bad)
		}
		for _, m := range []struct{ name, old, new string }{
			{"an element of a run", "this.alloc(objectBytes(7));\n    (after ? r.post : r.mid)", "(after ? r.post : r.mid)"},
			{"a record", "this.alloc(objectBytes(2) + arrayBytes", "this.alloc(arrayBytes"},
			{"the list of a record", "objectBytes(2) + arrayBytes(elems.length) + (t?.has", "objectBytes(2) + (t?.has"},
			{"the map entry of a new record", "? 0 : mapEntryBytes));", "? 0 : 0));"},
		} {
			if bad := run(m.old, m.new); len(bad) == 0 {
				t.Errorf("%s: the charges cover the records without that of %s", c.name, m.name)
			}
		}
	}
}
