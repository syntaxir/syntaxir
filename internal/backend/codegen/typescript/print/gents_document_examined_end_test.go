package print_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen"
	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// documentScanTypeScriptTest drives the library's Document directly with rules written by hand: main
// walks one scan site from the same start four times, the site turns hot at the second walk, the
// third records itself and the fourth, the rule last, takes the record. A walk matches the a
// characters, each iteration also reading the two characters after the one it matches, so that it
// examines two positions past the character where it ends. The entry of last must record that end,
// and an edit of the position before it must make the entry invalid.
const documentScanTypeScriptTest = `

let dsHit = false;
const dsWalk = (p: Parser): R => {
  const start = p.pos;
  let count = 0;
  for (;;) {
    const c = p.peek();
    if (c !== 97) break;
    const at = p.pos;
    p.pos = at + 1;
    p.peek();
    p.pos = at + 2;
    p.peek();
    p.pos = at + 1;
    count++;
    if (count === SCAN_HOT_SPAN) count = p.scanReach(1, start, count);
  }
  if (count >= SCAN_HOT_SPAN) p.scanEnd(1, start, count);
  return null;
};
const dsPlain = mkRule(1, "plain", [], 0, false, false, -1, true, []);
dsPlain.body = (p: Parser) => dsWalk(p);
const dsLast = mkRule(2, "last", [], 0, true, false, -1, true, []);
dsLast.docMemo = true;
dsLast.body = (p: Parser) => {
  const v = dsWalk(p);
  dsHit = (p as any).scanHit === true;
  return v;
};
const dsMain = mkRule(0, "main", [], 0, true, false, -1, true, []);
dsMain.docMemo = true;
dsMain.body = (p: Parser) => {
  for (let i = 0; i < 3; i++) {
    p.pos = 0;
    if (p.call(dsPlain, 0) === undefined) return undefined;
  }
  p.pos = 0;
  const v = p.call(dsLast, 0);
  if (v === undefined) return undefined;
  while (p.peek() >= 0) p.pos += p.psize;
  return v;
};

function dsEntry(d: any, rule: number): any {
  for (let e = d.memo.slots.at(0); e; e = e.next) if (e.rule === rule) return e;
  return null;
}

function dsExamined(d: any, rule: number): number | null {
  return dsEntry(d, rule)?.examined ?? null;
}

const runLen = 20;
for (const unit of [CodePoints, Bytes]) {
  const g = mkGrammar(1000, false, false, false);
  const bytes = encodeUTF8("a".repeat(runLen) + "bcd");
  const o = resolveOptions(g, { unit }, bytes);
  if (o instanceof Error) throw o;
  const d = new DocumentBase(g, dsMain, 0, bytes, { unit }, o);
  dsHit = false;
  const first = d.parse();
  if (first.error !== null) throw first.error;
  if (!dsHit) throw new Error("unit " + unit + ": the last walk did not take a record");
  const want = runLen + 2;
  const got = dsExamined(d, 2);
  if (got !== want) throw new Error("unit " + unit + ": the entry examined " + got + ", want " + want);
  if (d.edit(runLen + 1, runLen + 2, "x") !== null) throw new Error("edit failed");
  // The entry stays in its slot until a lookup or a store finds it, and is not valid then.
  const stale = dsEntry(d, 2);
  if (stale !== null && d.memo.advanceEntry(stale, 0, d.memo.edits)) throw new Error("unit " + unit + ": the entry is valid after an edit inside its examined range");
  const again = d.parse();
  const fresh = new DocumentBase(g, dsMain, 0, encodeUTF8(d.text()), { unit }, o).parse();
  if (marshal(again.node) !== marshal(fresh.node) || String(again.error) !== String(fresh.error)) throw new Error("unit " + unit + ": the edited parse differs from a fresh one");
}

// An edit decides the entries at the positions it replaces at once. It counts among the edits that such
// an entry lags behind, so one that lags behind more than 128 with it goes, as a lookup after it would
// miss the entry.
for (const behind of [1, 128, 129]) {
  const g = mkGrammar(1000, false, false, false);
  const bytes = encodeUTF8("a".repeat(runLen) + "bcd");
  const o = resolveOptions(g, { unit: Bytes }, bytes);
  if (o instanceof Error) throw o;
  const d = new DocumentBase(g, dsMain, 0, bytes, { unit: Bytes }, o) as any;
  if (d.parse().error !== null) throw new Error("the text does not parse");
  // Edits behind what the entry examined, which it takes only when an edit or a lookup finds it.
  for (let i = 1; i < behind; i++) if (d.edit(runLen + 3, runLen + 3, "z") !== null) throw new Error("edit failed");
  if (d.edit(0, 0, "x") !== null) throw new Error("edit failed");
  let moved = false;
  for (let e = d.memo.slots.at(1); e; e = e.next) {
    if (e.rule === 2) moved = e.pos === 1 && e.examined === runLen + 3 && e.vgen === behind;
  }
  if (moved !== (behind <= 128)) throw new Error("an entry " + behind + " edits behind moved with an edit at its position: " + moved);
}

// The end that decoding a character examined (decodedEnd), and the end that comparing a literal
// examined, in the entry of the call that made the comparison.
const decodedCases: [string, number, number][] = DECODED_CASES;
for (const [hex, pos, end] of decodedCases) {
  const b = new Uint8Array(Buffer.from(hex, "hex"));
  decodeRune(b, pos, b.length);
  const got = decodedEnd(b, pos, b.length, decodedSize);
  if (got !== end) throw new Error("decodedEnd(" + hex + ", " + pos + ") = " + got + ", want " + end);
}
const literalCases: [string, string, number, number, number][] = LITERAL_CASES;
for (const unit of [CodePoints, Bytes]) {
  for (const [literal, input, skip, wantCP, wantBytes] of literalCases) {
    const dsLit = mkRule(1, "lit", [], 0, true, false, -1, true, []);
    dsLit.docMemo = true;
    const cps = Array.from(literal).map((c) => c.codePointAt(0)!);
    const lit: Lit = { text: literal, cps, bytes: Array.from(encodeUTF8(literal)), replacement: cps.includes(0xfffd) };
    dsLit.body = (p: Parser) => p.matchLiteral(lit, 0, true);
    const root = mkRule(0, "main", [], 0, true, false, -1, true, []);
    root.docMemo = true;
    root.body = (p: Parser) => {
      for (let i = 0; i < skip; i++) {
        p.peek();
        p.pos += p.psize;
      }
      p.call(dsLit, 0);
      return undefined;
    };
    const g = mkGrammar(1000, false, false, false);
    const bytes = encodeUTF8(input);
    const o = resolveOptions(g, { unit }, bytes);
    if (o instanceof Error) throw o;
    const d = new DocumentBase(g, root, 0, bytes, { unit }, o);
    d.parse();
    let at = skip;
    if (unit === Bytes) at = encodeUTF8(Array.from(input).slice(0, skip).join("")).length;
    let got: number | null = null;
    for (let e = (d as any).memo.slots.at(at); e; e = e.next) if (e.rule === 1) got = e.examined;
    const want = unit === Bytes ? wantBytes : wantCP;
    if (got !== want) throw new Error("literal " + JSON.stringify(literal) + " in " + JSON.stringify(input) + " unit " + unit + ": examined " + got + ", want " + want);
  }
}
console.log("ok");
`

// TestTSDocumentExaminedEnds checks that, in a Document parse, a scan walk that takes the
// record of an earlier walk of its start examines what the record's walk examined. The test code is
// appended to a generated parser, whose library it drives. It also checks which entries at an edited
// position are too many edits behind to stay. As negative controls, the library whose hit does not touch
// the record's end must fail, and so must the one whose edit does not count itself.
func TestTSDocumentExaminedEnds(t *testing.T) {
	g, err := parseTest(`rule main = "a"*`)
	if err != nil {
		t.Fatal(err)
	}
	// The whole library (used-features off): the test code builds rules that the parser of this grammar
	// does not have.
	opts := common.GenOptions{Start: "main", Document: true, NoOpt: []string{codegen.UsedFeatures}}
	node := tooltest.RequireNode(t)
	// run runs the test code on the library that mutate changes, and returns what it prints and
	// whether it succeeded.
	run := func(mutate func(string) string) (string, bool) {
		code, err := codegentest.GenerateTSBundle(g, opts)
		if err != nil {
			t.Fatal(err)
		}
		src := string(code)
		if mutate != nil {
			src = mutate(src)
		}
		dir := t.TempDir()
		for name, content := range map[string]string{"package.json": `{"type": "module"}`, "parser.ts": src + documentScanScript(), "main.ts": `import "./parser.ts";` + "\n"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out, err := tooltest.NodeCombinedOutput(t, node, dir, "main.ts")
		return string(out), err == nil
	}
	if out, ok := run(nil); !ok || strings.TrimSpace(out) != "ok" {
		t.Fatalf("got %q, want ok", codegentest.Clip(out, 0))
	}
	for _, m := range []struct{ name, old, new, want string }{
		{"whose scan hit does not touch the record's end", "    this.documentTouch(rec.examined);\n", "", "the entry examined"},
		{"that keeps an entry at an edit one edit past the limit", "if (n + 1 - e.vgen > pendingEditLimit", "if (n - e.vgen > pendingEditLimit", "an entry 129 edits behind moved"},
	} {
		if out, ok := run(func(src string) string {
			if strings.Count(src, m.old) != 1 {
				t.Fatalf("the library has %d copies of %q, want 1", strings.Count(src, m.old), m.old)
			}
			return strings.Replace(src, m.old, m.new, 1)
		}); ok || !strings.Contains(out, m.want) {
			t.Errorf("the library %s must fail with %q: ok=%v\n%s", m.name, m.want, ok, codegentest.Clip(out, 0))
		}
	}
}

// documentScanScript returns the test code with the tables of cases.
func documentScanScript() string {
	decoded, err := json.Marshal(decodedEndTable)
	if err != nil {
		panic(err)
	}
	literals, err := json.Marshal(literalEndTable)
	if err != nil {
		panic(err)
	}
	return strings.NewReplacer("DECODED_CASES", string(decoded), "LITERAL_CASES", string(literals)).Replace(documentScanTypeScriptTest)
}

// decodedEndTable are the cases of the end that decoding a character examined: the input in
// hexadecimal, the byte position of the character and the end. The same cases are those of the
// library of generated Go parsers and of the engine.
var decodedEndTable = [][3]any{
	{"61", 0, 1}, {"c3a9", 0, 2}, {"e282ac", 0, 3}, {"f09f9880", 0, 4}, {"6162c3a9", 2, 4},
	{"ff", 0, 1}, {"80", 0, 1}, {"c080", 0, 1}, {"c1bf", 0, 1}, {"f5808080", 0, 1}, {"61ff62", 1, 2},
	{"c328", 0, 2}, {"e228", 0, 2}, {"f028", 0, 2}, {"e08080", 0, 2}, {"eda080", 0, 2},
	{"f0808080", 0, 2}, {"f4908080", 0, 2},
	{"e28228", 0, 3}, {"f09f28", 0, 3}, {"f09f9828", 0, 4}, {"7878f09f9828", 2, 6},
	{"c3", 0, 2}, {"e2", 0, 2}, {"e282", 0, 3}, {"f0", 0, 2}, {"f09f", 0, 3}, {"f09f98", 0, 4},
	{"61c3", 1, 3}, {"6162e282", 2, 5}, {"6162f09f98", 2, 6},
}

// literalEndTable are the cases of the end that comparing a literal examined, as in the tests of
// the library of generated Go parsers: the literal, the input, the characters to skip, and the end in
// code points and in bytes.
var literalEndTable = [][5]any{
	{"abc", "abc", 0, 3, 3}, {"abc", "abd", 0, 3, 3}, {"abc", "xbc", 0, 1, 1}, {"abc", "ab", 0, 3, 3},
	{"abc", "a", 0, 2, 2}, {"abc", "", 0, 1, 1}, {"abc", "zzabx", 2, 5, 5}, {"abc", "zzab", 2, 5, 5},
	{"abc", "zz", 2, 3, 3}, {"abc", "zzabc", 2, 5, 5},
	{"éb", "éx", 0, 2, 3}, {"éb", "éb", 0, 2, 3}, {"éb", "é", 0, 2, 3}, {"éb", "ex", 0, 1, 1},
	{"ab", "éé", 1, 2, 3}, {"ab", "ééa", 2, 4, 6}, {"b", "é", 0, 1, 1},
}
