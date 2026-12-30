package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// documentSlotsScript checks the slots of the memo of a TypeScript Document (DocSlots), which the library does
// not export: it takes the class from the memo of a Document.
const documentSlotsScript = `import { createDocument } from "./parser.ts";
type Slots = {
  list: { start: number; n: number; s: unknown[] | null }[]; n: number;
  at(pos: number): unknown; set(pos: number, e: unknown): void; need(pos: number, positions: number): number;
  edit(start: number, end: number, delta: number): void; bytes(): number;
};
const slotsOf = (d: unknown): Slots => (d as { memo: { slots: Slots } }).memo.slots;
const DocSlots = slotsOf(createDocument("").document).constructor as new () => Slots;
const chunk = 2048;
let state = 0;
const rnd = (n: number): number => {
  state = (Math.imul(state, 1103515245) + 12345) >>> 0;
  return Math.floor(state / 4294967296 * n);
};

// The slots against a map from the positions to the entries, over stores and edits that mostly fall on the
// borders of the chunks, with entries that stay at the start and at the end of an edit.
function matchMap(seed: number): void {
  state = seed * 7919;
  let n = 1 + rnd(20000), step = 0;
  const d = new DocSlots();
  let model = new Map<number, unknown>();
  const fail = (what: string): never => { throw new Error("seed " + seed + " step " + step + ": " + what); };
  const near = (): number => {
    if (d.list.length === 0 || rnd(4) === 0) return rnd(n);
    const c = d.list[rnd(d.list.length)]!;
    return Math.max(0, Math.min(n - 1, c.start + rnd(2) * c.n + rnd(5) - 2));
  };
  const check = (): void => {
    let at = 0, live = 0;
    d.list.forEach((c, i) => {
      if (c.start !== at || c.n < 1 || c.n > 2 * chunk) fail("chunk " + i + " holds " + c.n + " positions from " + c.start + ", want from " + at);
      if (c.n < chunk / 4 && i !== 0 && i !== d.list.length - 1) fail("chunk " + i + " holds " + c.n + " positions");
      if (c.s !== null && c.s.length !== c.n) fail("chunk " + i + " holds " + c.s.length + " slots for " + c.n + " positions");
      for (let k = 0; c.s !== null && k < c.n; k++) {
        const x = c.s[k];
        if (x === undefined) fail("no slot at " + (at + k));
        if (x === null) continue;
        live++;
        if (model.get(at + k) !== x) fail("another entry at " + (at + k));
      }
      at += c.n;
    });
    if (at !== d.n || at > n) fail("the chunks cover " + at + " positions, counted " + d.n + ", of " + n);
    if (live !== model.size) fail(live + " entries, want " + model.size);
    for (const [pos, x] of model) if (d.at(pos) !== x) fail("a lookup misses the entry at " + pos);
  };
  for (; step < 150; step++) {
    let counted = d.bytes();
    for (let k = rnd(60); k > 0; k--) {
      const pos = near(), x = { pos };
      counted += d.need(pos, n);
      if (d.at(pos) !== (model.get(pos) ?? null)) fail("a store finds another entry at " + pos);
      d.set(pos, x);
      model.set(pos, x);
    }
    if (d.bytes() !== counted) fail("the slots hold " + d.bytes() + " bytes, the stores counted " + counted);
    check();
    let start = near(), end = near();
    if (start > end) [start, end] = [end, start];
    if (rnd(2) === 0) end = Math.min(n - 1, start + rnd(4));
    const ins = n > 60000 ? 0 : [0, 0, 1, 2, end - start, chunk - 1, 2 * chunk, 20000][rnd(8)]!;
    const delta = ins - (end - start);
    const atStart = model.get(start), atEnd = model.get(end), covered = d.n;
    for (let pos = start; pos <= end; pos++) if (d.at(pos) !== null) d.set(pos, null);
    d.edit(start, end, delta);
    const next = new Map<number, unknown>();
    for (const [pos, x] of model) {
      if (pos < start) next.set(pos, x);
      else if (pos > end) next.set(pos + delta, x);
    }
    n += delta;
    model = next;
    const keep = (pos: number, x: unknown): void => {
      d.need(pos, 0);
      d.set(pos, x);
      model.set(pos, x);
    };
    if (atStart !== undefined && start < covered && rnd(2) === 0) keep(start, atStart);
    if (atEnd !== undefined && end + delta !== start && rnd(2) === 0) keep(end + delta, atEnd);
    check();
  }
}
for (let seed = 1; seed <= 60; seed++) matchMap(seed);
console.log("model ok");

// An insertion of 500 million positions makes more chunks than a call takes arguments.
{
  const d = new DocSlots();
  d.need(10, 100);
  d.need(99, 100);
  const x = {};
  d.set(99, x);
  try {
    d.edit(5, 5, 500e6);
    console.log("insertion", d.n === 500e6 + 100 && d.list.length > 200000 && d.at(500e6 + 99) === x ? "ok" : "wrong");
  } catch (e) {
    console.log("insertion", (e as Error).name);
  }
}

// After an error near the start of a long text, the deletion of the rest looks for entries only at the
// positions that the parse reached.
{
  const text = "ab;!" + "x".repeat(1 << 20);
  const d = createDocument(text).document!;
  if (d.parse().error === null) throw new Error("the text parses");
  const slots = slotsOf(d);
  if (slots.n === 0 || slots.n > chunk) throw new Error("the slots cover " + slots.n + " positions");
  const covered = slots.n, at = slots.at;
  let looked = 0;
  slots.at = function (pos) { looked++; return at.call(this, pos); };
  if (d.edit(4, text.length, "") !== null) throw new Error("edit");
  console.log("deletion", looked <= covered ? "ok" : "looks past the slots");
}
`

// TestTSDocumentSlots checks the slots of the memo of a TypeScript Document against a map from the positions to
// the entries, with their count of bytes, and the work of two edits: an insertion that makes more chunks than a
// call takes arguments, and the deletion of a long text of which a parse reached only the start. As negative
// controls, a library that passes the chunks as arguments fails the first, and one that looks at every deleted
// position fails the second.
func TestTSDocumentSlots(t *testing.T) {
	t.Parallel()
	g, err := parseTest("@start\nrule main = item* $$\nrule item = word \";\"\nrule word = [a-z]+")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, old, new, want string }{
		{"library", "", "", "model ok\ninsertion ok\ndeletion ok\n"},
		{"chunks as arguments", "    for (const c of made) list.push(c);\n", "    list.push(...made);\n", "model ok\ninsertion RangeError\ndeletion ok\n"},
		{"every deleted position", "last = Math.min(end, slots.n - 1)", "last = end", "model ok\ninsertion ok\ndeletion looks past the slots\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := codegentest.RunTSGrammarScriptBundle(t, g, documentSlotsScript, common.GenOptions{Start: "main", Document: true}, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
				code, err := codegentest.GenerateTSBundle(g, opts)
				if err != nil || c.old == "" {
					return code, err
				}
				if n := strings.Count(string(code), c.old); n != 1 {
					t.Fatalf("the library has %d copies of %q, want 1", n, c.old)
				}
				return []byte(strings.Replace(string(code), c.old, c.new, 1)), nil
			})
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}
