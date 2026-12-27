package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// frozenHelpers are the parts that the scripts of TestTSDocumentFrozenValues share. A lock is
// Object.freeze or Object.seal, and locked applies it to a value before it reads anything of it, as a
// deep freeze does.
const frozenHelpers = `
const locks = [["freeze", Object.freeze], ["seal", Object.seal]] as const;
const fail = (msg: string): never => { console.log(msg); process.exit(0); };
const assigned = (o: any, name: string, v: unknown): boolean => {
  try { o[name] = v; } catch (e) { if (e instanceof TypeError) return false; throw e; }
  return true;
};
`

// frozenViewsScript reads Node results of Documents that were frozen or sealed first. VIEWS is whether
// the library places reused values under views (false in the reference build, which copies them).
const frozenViewsScript = frozenHelpers + `
const views = VIEWS;
let reached = 0;
try {
for (const [how, lock] of locks) {
  const doc = createDocument("(ab;cd;)(ef;gh;)").document!;
  doc.parse();
  if (doc.edit(0, 0, "x") !== null) fail("edit");
  const r = doc.parse();
  const locked = (n: Node | null): void => {
    if (n === null) return;
    if (n[viewLink] !== undefined) reached++;
    lock(n);
    const kids = n.children;
    if (n.children !== kids) fail(how + ": children read twice");
    const fields = n.fields;
    if (n.fields !== fields) fail(how + ": fields read twice");
    for (const f of fields) {
      if (n.field(f.name) !== f.value) fail(how + ": field " + f.name + " read twice");
      if (f.value instanceof Node) locked(f.value);
    }
    for (const k of kids) locked(k);
  };
  locked(r.node);
  if (marshal(r.node) !== marshal(parse(doc.text()).node)) fail(how + ": " + marshal(r.node));
  // An assignment to the children of a view, before and after their first read.
  for (const readFirst of [false, true]) {
    const d = createDocument("(ab;cd;)(ef;gh;)").document!;
    d.parse();
    if (d.edit(0, 0, "x") !== null) fail("edit");
    const list = d.parse().node!.children[1]!;
    if (views && list[viewLink] === undefined) fail("the list is no view");
    lock(list);
    if (readFirst && list.children.length !== 2) fail(how + ": " + list.children.length + " children");
    const ok = assigned(list, "children", noNodes);
    if (ok !== (how === "seal")) fail(how + ": an assignment " + (ok ? "succeeded" : "failed"));
    if (list.children.length !== (ok ? 0 : 2)) fail(how + ": " + list.children.length + " children after an assignment");
  }
}
} catch (e) { fail(String(e)); }
if (views && reached === 0) fail("no view was reached");
console.log("ok");
`

// frozenTypedScript reads the lazy typed values of Documents that were frozen or sealed first.
const frozenTypedScript = `import { createDocument, parseValue } from "./parser.ts";
` + frozenHelpers + `
try {
for (const [how, lock] of locks) {
  const doc = createDocument("ab,x;cde,yz;").document!;
  doc.parseValue();
  if (doc.edit(0, 0, "f,g;") !== null) fail("edit");
  const locked = (v: any): void => {
    if (v === null || typeof v !== "object") return;
    lock(v);
    for (const k of Object.keys(v)) {
      const first = v[k];
      if (v[k] !== first) fail(how + ": " + k + " read twice");
      locked(first);
    }
  };
  const value = doc.parseValue().value;
  locked(value);
  const want = JSON.stringify(parseValue(doc.text()).value);
  if (JSON.stringify(value) !== want) fail(how + ": " + JSON.stringify(value));
  // An assignment to a lazy property, before and after its first read.
  for (const readFirst of [false, true]) {
    const d = createDocument("ab,x;cde,yz;").document!;
    const w = d.parseValue().value as any;
    lock(w);
    if (readFirst && w.Ps.length !== 2) fail(how + ": " + w.Ps.length + " pairs");
    const ok = assigned(w, "Ps", 7);
    if (ok !== (how === "seal")) fail(how + ": an assignment " + (ok ? "succeeded" : "failed"));
    if (ok ? w.Ps !== 7 : w.Ps.length !== 2) fail(how + ": Ps after an assignment");
  }
}
} catch (e) { fail(String(e)); }
console.log("ok");
`

// TestTSDocumentFrozenValues checks that a value of a TypeScript Document that the host froze or sealed
// before reading it gives every read the value that it gives unlocked, the same one on each read, and
// takes or refuses an assignment as a data property does: for the views of a Node result and for the lazy
// typed values. A library that redefines a lazy property whether it can or not must fail.
func TestTSDocumentFrozenValues(t *testing.T) {
	views := map[bool]string{true: "true", false: "false"}[documentViews]
	redefine := func(t *testing.T, src string) string {
		const old, repl = "if (Reflect.defineProperty(o, name, ", "if (Object.defineProperty(o, name, "
		if n := strings.Count(src, old); n != 1 {
			t.Fatalf("mutant: the parser has %d copies of %q, want 1", n, old)
		}
		return strings.Replace(src, old, repl, 1)
	}
	for _, c := range []struct {
		name, grammar string
		// module is appended to the parser, to read its hidden names, and main is the program.
		module, main string
		opts         common.GenOptions
		lazy         bool
	}{
		{"views", documentWorkGrammar, strings.Replace(frozenViewsScript, "VIEWS", views, 1), `import "./parser.ts";`, common.GenOptions{Start: "main", Document: true}, documentViews},
		{"typed", typedSharingGrammar, "", frozenTypedScript, common.GenOptions{Document: true, Types: true}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, err := parseTest(c.grammar)
			if err != nil {
				t.Fatal(err)
			}
			run := func(mutate bool) string {
				return strings.TrimSpace(codegentest.RunTSGrammarScriptBundle(t, g, c.main, c.opts, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
					code, err := codegentest.GenerateTSBundle(g, opts)
					if err != nil {
						return nil, err
					}
					src := string(code)
					if mutate {
						src = redefine(t, src)
					}
					return []byte(src + c.module), nil
				}))
			}
			if out := run(false); out != "ok" {
				t.Fatal(out)
			}
			if !c.lazy {
				return
			}
			if out := run(true); out == "ok" {
				t.Error("the mutant that redefines every lazy property passes")
			}
		})
	}
}
