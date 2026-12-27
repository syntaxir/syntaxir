package print_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// documentViewsGrammar has a struct rule, pair, whose action reads a member of each item it captures
// and the position of a node of one, so that an edit inside a pair before its items evaluates the pair
// again over the items that the edit moved; its field L and the field N of its field A are one node.
const documentViewsGrammar = `type I = { N node[string] }
type P = { A I; B I; E int; L node[string] }
@start
rule main = x* pair* $$
rule x = "x"
rule pair P = "(" " "* a:item b:item ")" => P{A: $a, B: $b, E: $b.N.End, L: $a.N}
rule item I = n:name ";" => I{N: $n}
rule name = [a-z]+ #atomic`

// documentWorkGrammar has pairs that read no position, in a body whose result a Document reuses
// after an edit before it.
const documentWorkGrammar = `type I = { N node[string] }
type P = { A I; B I; L node[string] }
@start
rule main = x* body $$
rule x = "x"
rule body = pair*
rule pair P = "(" " "* a:item b:item ")" => P{A: $a, B: $b, L: $a.N}
rule item I = n:name ";" => I{N: $n}
rule name = [a-z]+ #atomic`

// documentHostGrammar has a rule, wrap, whose action reads a capture of a capture of a use that a
// Document reuses under a shift when an edit lands inside the wrap before it: the capture z that one
// alternative of entry has and the other lacks.
const documentHostGrammar = `@start
rule main = x* body $$
rule x = "x"
rule body = wrap*
rule wrap = "[" " "* u:use v:use "]" => ($u, $v, $u.$e.$z, $v.$e.$z)
rule use = "(" e:entry ")"
rule entry = k:word "=" v:word / k:word "!" z:word
rule word = [a-z]+ #atomic`

// documentViewsScript runs Documents and prints a JSON object of named checks, each true or a string
// that says what failed: those of PART "views" on documentViewsGrammar, that of PART "work" on
// documentWorkGrammar, and that of PART "host" on documentHostGrammar. VIEWS is whether the library places reused values under views (false in the
// reference build, which copies them); the checks of views are not made there.
const documentViewsScript = `
{
  const views = VIEWS, part = PART;
  // viewTarget and viewDist read the link of a view: the stored node it shows and its distance.
  const viewTarget = (n: Node): Node => n[viewLink]?.target ?? n;
  const viewDist = (n: Node): number => n[viewLink]?.dist ?? 0;
  const checks: { [name: string]: true | string } = {};
  const check = (name: string, ok: boolean, why: () => string): void => {
    if (checks[name] === undefined || checks[name] === true) checks[name] = ok ? true : why();
  };
  const doc = (s: string): Document => {
    const { document, error } = createDocument(s);
    if (document === null) throw error;
    return document;
  };
  const edit = (d: Document, start: number, end: number, text: string): ParseResult => {
    const err = d.edit(start, end, text);
    if (err !== null) throw err;
    return d.parse();
  };
  // clip returns where the texts a and b first differ, with some context.
  const clip = (a: string, b: string): string => {
    let i = 0;
    while (i < a.length && a[i] === b[i]) i++;
    const at = Math.max(0, i - 40);
    return "..." + a.slice(at, i + 80) + " != ..." + b.slice(at, i + 80);
  };
  // same checks that the result r of a Document equals a parse of its text from scratch.
  const same = (what: string, d: Document, r: ParseResult): void => {
    const fresh = parse(d.text());
    check("results", marshal(r.node) === marshal(fresh.node) && String(r.error) === String(fresh.error), () => what + ": " + clip(marshal(r.node), marshal(fresh.node)));
  };
  // walk returns every node that a result reaches through children and fields.
  const walk = (n: Node | null): Node[] => {
    const out: Node[] = [], seen = new Set<Node>(), todo: (Node | null)[] = [n];
    while (todo.length !== 0) {
      const k = todo.pop()!;
      if (k === null || seen.has(k)) continue;
      seen.add(k);
      out.push(k);
      for (const c of k.children) todo.push(c);
      for (const f of k.fields) if (f.value instanceof Node) todo.push(f.value);
    }
    return out;
  };
  // pairs returns the pair structs of a result in the order of their positions.
  const pairs = (r: ParseResult): Node[] => walk(r.node).filter(k => k.type === "P").sort((a, b) => a.start - b.start);

  if (part === "views") {
    // Results, earlier trees and sharing, through edits inside a pair before its items, an insertion
    // before the pairs, and the deletions that undo them.
    const d = doc("(ab;cd;)".repeat(40));
    const r0 = d.parse();
    same("first", d, r0);
    const before = marshal(r0.node);
    const r1 = edit(d, 1, 1, " ");
    same("inside", d, r1);
    const r2 = edit(d, 0, 0, "x");
    same("before", d, r2);
    const r3 = edit(d, 0, 1, "");
    same("undone", d, r3);
    const r4 = edit(d, 1, 2, "");
    same("undone inside", d, r4);
    check("earlier trees", marshal(r0.node) === before, () => "the first tree reads " + clip(marshal(r0.node), before));
    for (const r of [r0, r1, r2, r3, r4]) {
      for (const p of pairs(r)) {
        const a = p.field("A") as Node;
        check("sharing", p.field("L") === a.field("N"), () => "a pair at " + p.start + " holds two objects for one node");
      }
    }
    if (views) {
      // The items of the last pairs are the stored nodes again: the distances of the edits cancel.
      const last = (r: ParseResult): Node => pairs(r)[39]!.field("B") as Node;
      check("normal form", last(r4) === last(r0) && viewTarget(last(r2)) === last(r0), () => "the item after the undone edits is " + viewDist(last(r4)) + " away from the stored one");
      for (const r of [r1, r2, r3, r4]) {
        for (const n of walk(r.node)) {
          check("normal form", viewTarget(viewTarget(n)) === viewTarget(n), () => "a view shows a view");
        }
      }
    }
  }

  if (views && part === "views") {
    // An action that reads a member of a reused item reads it through the item's target, without the
    // accessors of the view: the view of the item that the pair holds keeps its accessor of vals.
    const d = doc("(ab;cd;)(ef;gh;)");
    d.parse();
    const r = edit(d, 1, 1, " ");
    // The first pair is found through children alone, which read no field values of a view.
    let first: Node | null = null;
    for (const todo: (Node | null)[] = [r.node]; first === null && todo.length !== 0;) {
      const k = todo.shift()!;
      if (k === null) continue;
      if (k.type === "P") first = k;
      else todo.push(...k.children);
    }
    const a = first!.field("A") as Node;
    const desc = Object.getOwnPropertyDescriptor(a, "vals");
    check("lazy reads", viewDist(a) === 1 && desc !== undefined && desc.get !== undefined, () => "the view of the item at distance " + viewDist(a) + " has vals as " + (desc?.get !== undefined ? "an accessor" : "data"));
    // A view reads like the node that a parse from scratch builds: the same keys in the same order,
    // and the same JSON.
    const fresh = pairs(parse(d.text()))[0]!.field("A") as Node;
    check("keys", JSON.stringify(Object.keys(a)) === JSON.stringify(Object.keys(fresh)), () => Object.keys(a) + " != " + Object.keys(fresh));
    check("keys", JSON.stringify(a) === JSON.stringify(fresh), () => JSON.stringify(a) + " != " + JSON.stringify(fresh));
  }

  if (views && part === "work") {
    // The placements of a parse after an edit before the pairs do not depend on the length of the text.
    let placed = 0;
    const place = placeNode;
    placeNode = (x: Node, d: number): Node => {
      placed++;
      return place(x, d);
    };
    try {
      const counts: number[] = [];
      for (const n of [500, 2000]) {
        const d = doc("(ab;cd;)".repeat(n));
        d.parse();
        placed = 0;
        edit(d, 0, 0, "x");
        counts.push(placed);
      }
      check("work", counts[0] === counts[1] && counts[0]! > 0, () => "placements " + counts.join(" and "));
    } finally {
      placeNode = place;
    }
  }
  if (views && part === "host") {
    // A field that the host writes on a view is read by the host there, and not by a later parse,
    // which reads the fields of the node that the view shows. A field that the host adds to a view
    // is absent to the parse, and a field that it sets keeps the stored value for the parse.
    const d = doc("[(a=b)(c!d)][(e=f)(g!h)]");
    d.parse();
    const wrap = (r: ParseResult): Node => (r.node!.children[1]!.children[0] as Node);
    const r1 = edit(d, 0, 0, "x");
    const u = wrap(r1).children[0]!, v = wrap(r1).children[1]!;
    const eu = u.field("e") as Node, ev = v.field("e") as Node;
    setField(eu, "z", "added");
    setField(ev, "z", "set");
    check("host writes", eu.field("z") === "added" && ev.field("z") === "set", () => "the host reads " + eu.field("z") + " and " + ev.field("z") + " from the views it wrote");
    // Removing the x and inserting a space inside the first wrap places its uses at the distance of r1
    // again, so the parse reads the same view objects, and evaluates the wrap again.
    d.edit(0, 1, "");
    const r2 = edit(d, 1, 1, " ");
    check("host writes", wrap(r2).children[0] === u, () => "the use is another object than the one the host wrote");
    // The use nodes are unlabeled, so the JSON of r2 holds their elements and no field: the host's
    // writes cannot reach it, and r2 differs from a parse from scratch only when the wrap's action,
    // which reads $u.$e.$z and $v.$e.$z, reads a write.
    same("host", d, r2);
    check("host writes", checks["results"] === true, () => String(checks["results"]));
  }
  console.log(JSON.stringify(checks));
}
`

// documentViewsMutants are the broken libraries of the negative control of TestTSDocumentViews: each
// replaces old with new, and the check named fails.
var documentViewsMutants = []struct{ name, old, new, check string }{
	// An action read of a field of a view reads the view's own properties, which the host can write.
	{"parse reads host writes", "    const i = fieldIndex(l === undefined ? n : l.target, name);\n    if (i < 0) return undefined;\n    if (l === undefined) return n.vals[i];\n    const x = l.target.vals[i]!;\n    return x instanceof Node ? this.place(x, l.dist) : x;\n", "    const i = fieldIndex(n, name);\n    return i < 0 ? undefined : n.vals[i];\n", "host writes"},
	// A memo hit returns the value at its stored positions.
	{"shift not placed", "      e.node = this.placeReused(n, e.shift);\n", "", "results"},
	// A view of a view adds the distance of the view twice.
	{"shift of a shift adds twice", "    d += l.dist;\n  }\n  if (d === 0) return x;", "    d += 2 * l.dist;\n  }\n  if (d === 0) return x;", "results"},
	// Each placement makes a view of its own.
	{"view made twice", "  let v = m.get(d)?.deref();\n", "  let v: Node | undefined = undefined;\n", "sharing"},
	// A view is found by its stored node alone.
	{"identity by stored node", "  let v = m.get(d)?.deref();\n", "  let v = m.values().next().value?.deref();\n", "results"},
	// An action read of a field of a view reads its vals.
	{"read triggers accessor", "    const x = l.target.vals[i]!;\n    return x instanceof Node ? this.place(x, l.dist) : x;\n", "    return n.vals[i];\n", "lazy reads"},
	// Making a view moves its target.
	{"later parse changes an earlier tree", "  v.start = x.start + d;\n", "  v.start = x.start += d;\n", "earlier trees"},
}

// TestTSDocumentViews checks the views that a TypeScript Document places reused values under (record
// 082): its results equal parses from scratch through edits that move pairs and their items, trees of
// earlier parses keep their positions, a node that a struct holds twice is one object, views are in
// normal form and give the stored node back when the distances of edits cancel, an action read of a
// member of a view does not trigger its accessors, a view has the keys and the JSON of the node built
// from scratch, and the views placed by a parse after an edit before the pairs do not depend on the
// length of the text, on a grammar whose pairs read no position; and a field that the host writes or adds on a
// view is read by the host from that view and not by a later parse. In the reference build, which copies reused values, the checks of views pass by
// construction. The mutants of documentViewsMutants must each fail their check.
func TestTSDocumentViews(t *testing.T) {
	g, err := parseTest(documentViewsGrammar)
	if err != nil {
		t.Fatal(err)
	}
	gw, err := parseTest(documentWorkGrammar)
	if err != nil {
		t.Fatal(err)
	}
	node := tooltest.RequireNode(t)
	code, err := codegentest.GenerateTSBundle(g, common.GenOptions{Start: "main", Document: true})
	if err != nil {
		t.Fatal(err)
	}
	work, err := codegentest.GenerateTSBundle(gw, common.GenOptions{Start: "main", Document: true})
	if err != nil {
		t.Fatal(err)
	}
	gh, err := parseTest(documentHostGrammar)
	if err != nil {
		t.Fatal(err)
	}
	host, err := codegentest.GenerateTSBundle(gh, common.GenOptions{Start: "main", Document: true})
	if err != nil {
		t.Fatal(err)
	}
	views := map[bool]string{true: "true", false: "false"}[documentViews]
	run := func(src, part string) map[string]any {
		script := strings.NewReplacer("VIEWS", views, "PART", `"`+part+`"`).Replace(documentViewsScript)
		dir := t.TempDir()
		for name, content := range map[string]string{"package.json": `{"type": "module"}`, "parser.ts": src + script, "main.ts": `import "./parser.ts";` + "\n"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out, err := tooltest.NodeCombinedOutput(t, node, dir, "main.ts")
		if err != nil {
			return map[string]any{"run": string(out)}
		}
		var checks map[string]any
		if err := json.Unmarshal(out, &checks); err != nil {
			t.Fatalf("output %q: %v", out, err)
		}
		return checks
	}
	checks := run(string(code), "views")
	for name, v := range run(string(work), "work") {
		checks[name] = v
	}
	for name, v := range run(string(host), "host") {
		if name != "results" || v != true {
			checks[name] = v
		}
	}
	for name, v := range checks {
		if v != true {
			t.Errorf("%s: %v", name, v)
		}
	}
	want := []string{"results", "earlier trees", "sharing"}
	if documentViews {
		want = append(want, "normal form", "lazy reads", "keys", "work", "host writes")
	}
	for _, name := range want {
		if _, ok := checks[name]; !ok {
			t.Errorf("the script made no check %q", name)
		}
	}
	if !documentViews {
		return
	}
	for _, m := range documentViewsMutants {
		src, part := string(code), "views"
		if m.check == "host writes" {
			src, part = string(host), "host"
		}
		if n := strings.Count(src, m.old); n != 1 {
			t.Fatalf("mutant %q: the library has %d copies of %q, want 1", m.name, n, m.old)
		}
		got := run(strings.Replace(src, m.old, m.new, 1), part)
		if got[m.check] == true {
			t.Errorf("mutant %q passes the check %q: %v", m.name, m.check, got)
		}
	}
}
