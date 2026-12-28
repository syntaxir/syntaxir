package print_test

import (
	"encoding/json"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// layoutsScript builds nodes as a program may, and prints what the module then keeps: the names in the
// lists of the layouts that the layout of a node without fields leads to, and the number of those
// layouts, after nodes of one name each and after a node of many names. It fails unless the nodes hold
// their fields, nodes of one shape made before the bound share their layout, and a repeated name keeps
// its first place and the last value.
const layoutsScript = `
import { layoutLinks, Node } from "./parser.ts";
import type { NodeField, Value } from "./parser.ts";

const make = (names: string[], value: (i: number) => Value): any =>
  new Node("T", "", 0, 0, "", [], names.map((name, i): NodeField => ({ name, value: value(i) })), false, false);
const root = make([], () => null).layout;
const kept = (): { names: number; layouts: number } => {
  const seen = new Set<any>([root]);
  for (const l of seen) {
    if (l.id < 0) continue;
    const links = layoutLinks[l.id]!;
    if (links.last !== null) seen.add(links.last);
    if (links.next !== null) for (const x of links.next.values()) seen.add(x);
  }
  let names = 0;
  for (const l of seen) names += l.names.length;
  return { names, layouts: seen.size };
};
const check = (n: any, names: string[], what: string): void => {
  if (n.fields.length !== names.length) throw new Error(what + " has " + n.fields.length + " fields, want " + names.length);
  names.forEach((name, i) => {
    if (n.fields[i].name !== name || n.fields[i].value !== i || n.field(name) !== i) throw new Error(what + ": the field " + name + " is wrong");
  });
};

if (make(["p", "q"], (i) => i).layout !== make(["p", "q"], (i) => i).layout) throw new Error("two nodes of one shape have two layouts");
const twice = make(["a", "b", "a"], (i) => i);
if (JSON.stringify(twice.fields) !== '[{"name":"a","value":2},{"name":"b","value":1}]') throw new Error("a repeated name: " + JSON.stringify(twice.fields));

for (let k = 0; k < 2000; k++) check(make(["n" + k], (i) => i), ["n" + k], "a node of one name");
const narrow = kept();
const wide = Array.from({ length: 1500 }, (_, i) => "w" + i);
check(make(wide, (i) => i), wide, "the wide node");
check(make(wide, (i) => i), wide, "the second wide node");
for (let k = 0; k < 70000; k++) make(["m" + k], (i) => i);
check(make(["z", "y"], (i) => i), ["z", "y"], "a node past the bound");
console.log(JSON.stringify({ narrow, all: kept() }));
`

// maxLayoutNames is the bound of the library on the names in the lists of the layouts it keeps.
const maxLayoutNames = 1 << 16

// TestLayoutsBounded checks that the layouts that the TypeScript library keeps for nodes to share hold a
// bounded number of names, however many nodes a program builds, with however many fields: a node of k
// fields extends k layouts, so a bound on their number alone bounds nothing for wide nodes. As a negative
// control, the library without the bound keeps more.
func TestLayoutsBounded(t *testing.T) {
	t.Parallel()
	g, err := parseTest(`rule main = "a"`)
	if err != nil {
		t.Fatal(err)
	}
	type size struct{ Names, Layouts int }
	run := func(mutate func(string) string) (narrow, all size) {
		out := codegentest.RunTSGrammarScriptBundle(t, g, layoutsScript, common.GenOptions{Start: "main"}, func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
			b, err := codegentest.GenerateTSBundle(g, o)
			if err != nil {
				return nil, err
			}
			s := string(b) + "\nexport { layoutLinks };\n"
			if mutate != nil {
				s = mutate(s)
			}
			return []byte(s), nil
		})
		var got struct{ Narrow, All size }
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return got.Narrow, got.All
	}
	narrow, all := run(nil)
	if narrow.Layouts < 2000 {
		t.Errorf("the library keeps %d layouts of 2000 nodes of one name each, want them all", narrow.Layouts)
	}
	if all.Names > maxLayoutNames || all.Layouts > maxLayoutNames+1 {
		t.Errorf("the library keeps %d layouts with %d names, want at most %d names", all.Layouts, all.Names, maxLayoutNames)
	}
	const bound = "    if (layoutNames + names.length > maxLayoutNames) {\n      return { names, id: -1 };\n    }\n"
	_, unbounded := run(func(s string) string {
		if strings.Count(s, bound) != 1 {
			t.Fatal("the library has no bound to remove: the control proves nothing")
		}
		return strings.Replace(s, bound, "", 1)
	})
	if unbounded.Names <= maxLayoutNames {
		t.Errorf("without the bound the library keeps %d names, want more than %d", unbounded.Names, maxLayoutNames)
	}
}
