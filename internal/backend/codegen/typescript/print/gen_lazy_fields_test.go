package print_test

import (
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// TestLazyFieldsTS pins the setting ts-lazy-fields: with it on, a node keeps its fields as a shared layout of names
// and an array of values and makes the records of fields on their first read; with it off, a node makes the records
// as its fields are set, as in the reference form.
func TestLazyFieldsTS(t *testing.T) {
	t.Parallel()
	on := libOnlyText(t, lazyFieldsOn(common.GenOptions{}))
	off := libOnlyText(t, common.GenOptions{NoOpt: []string{"ts-lazy-fields"}})
	for _, c := range []struct {
		text    string
		on, off bool
	}{
		{"n.layout = extendLayout(n.layout, name);", true, true},
		{"function keepFieldRecords(_n: Node): void {}\n", true, false},
		{"function keepFieldRecords(n: Node): void {\n  n.cache = fieldRecords(n);\n}\n", false, true},
		{"const fieldArrays = 1;\nconst fieldRecordBytes = 0;\n", true, false},
		{"const fieldArrays = 2;\nconst fieldRecordBytes = objectBytes(2);\n", false, true},
	} {
		if strings.Contains(on, c.text) != c.on || strings.Contains(off, c.text) != c.off {
			t.Errorf("%q: in the library on %v, off %v; want %v and %v", c.text, strings.Contains(on, c.text), strings.Contains(off, c.text), c.on, c.off)
		}
	}
}

// lazyFieldsOn turns the setting ts-lazy-fields on in the options.
func lazyFieldsOn(o common.GenOptions) common.GenOptions {
	o.Opt = map[string]int{"ts-lazy-fields": 1}
	return o
}

// lazyFieldsGrammar has nodes whose fields share a first name and differ in the second (x then y, x then z), so
// that a layout is extended by two names, and a field set twice (s in a repetition).
const lazyFieldsGrammar = `type P = { K string; V string }
@start
rule main = (e:entry -" "*)* $$
rule entry = x:"a" y:"b" / x:"a" z:"c" / p:pair / l:list
rule pair P = k:word "=" v:word #atomic => P{K: text($k), V: text($v)}
rule list = "[" (s:word ","?)* "]"
rule word = [a-z]+ #atomic
`

var lazyFieldsInputs = []string{"", "ab", "ac", "ab ac ab", "ac ab ac ac", "k=v ab", "[a,b,c] ac", "[] ab [x] ac k=w", "ad"}

// lazyFieldsOperatorGrammars build the applications of operators without actions, whose nodes the library makes
// with the fields lhs, op and rhs of their kind: tuples, and nodes of the operators' named node type.
var lazyFieldsOperatorGrammars = []string{`@start
rule main = #operators {
    operand num
    level { infix left "+" }
    level { prefix "-" }
    level { postfix "!" }
}
rule num = [0-9]
`, `type Expr = node[_]
@start
rule main Expr = #operators {
    operand num
    level { infix left "+" }
    level { prefix "-" }
    level { postfix "!" }
}
rule num Expr = [0-9]
`}

var lazyFieldsOperatorInputs = []string{"", "1", "1+2", "1+2+3", "-1", "1!", "-1!+2", "--1!!", "+", "1+", "1+-2!"}

// lazyFieldsScript parses texts with a Document, reads the fields of every node of each result, edits the text
// in front of what it read and parses again. It fails unless every node returns the same array of fields on each
// read, each record holds exactly a name and the value the node gives for that name, the names follow the order of
// the fields, and a field set again holds its new value in the node and in its record.
const lazyFieldsScript = `
const walk = (n, seen, f) => {
  if (!(n instanceof Node) || seen.has(n)) return;
  seen.add(n);
  f(n);
  for (const c of n.children) walk(c, seen, f);
  for (const r of n.fields) walk(r.value, seen, f);
};
const check = (root, where) => {
  let nodes = 0;
  walk(root, new Set(), n => {
    nodes++;
    const a = n.fields;
    if (n.fields !== a) throw new Error(where + ": a second read of fields returned another array");
    for (const r of a) {
      if (Object.keys(r).join() !== "name,value") throw new Error(where + ": a record has the keys " + Object.keys(r).join());
      if (n.field(r.name) !== r.value) throw new Error(where + ": the record of " + r.name + " holds another value than the node");
    }
  });
  return nodes;
};
const texts = ["ab ac k=v [a,b] ac", "[x,y,z] ab ac", "k=v k=w ab"];
let total = 0;
for (const s of texts) {
  const made = createDocument(s, { unit: CodePoints });
  if (made.error !== null) throw made.error;
  const d = made.document;
  let r = d.parse();
  if (r.error !== null) throw r.error;
  total += check(r.node, s);
  for (const ins of ["ab ", "ac ", "[q] "]) {
    if (d.edit(0, 0, ins) !== null) throw new Error("edit rejected");
    r = d.parse();
    if (r.error !== null) throw r.error;
    total += check(r.node, ins + s);
  }
  // A field set again holds the new value, in the node and in the record that a read made before.
  walk(r.node, new Set(), n => {
    for (const f of n.fields) {
      setField(n, f.name, "again");
      if (n.field(f.name) !== "again") throw new Error(s + ": the field " + f.name + " set again holds another value than the node");
    }
  });
  check(r.node, s + " set again");
}
if (total === 0) throw new Error("no node was checked");
console.log("checked " + total);
`

// lazyFieldsMutants change the library in one way each. Those without script are caught by the results of the
// parsers against the engine's, the others by the reads of lazyFieldsScript.
var lazyFieldsMutants = []struct {
	name, old, new string
	script         bool
}{
	{"a layout extended by another name returns the last extension", "if (links.last !== null && links.lastName === name) {", "if (links.last !== null) {", false},
	{"setting a field again leaves its value", "    n.vals[i] = v;\n", "", true},
	{"an infix application names its fields in another order", "        layout = infixLayout;\n", "        layout = extendLayout(prefixLayout, \"lhs\");\n", false},
	{"a node of a named node type has no fields", "  setFields(n, layout, vals);\n  n.base = base;\n", "  n.base = base;\n", false},
	{"the records of fields are made on every read", "      if (!Object.isFrozen(this)) this.cache = c;\n", "", true},
	{"a moved node keeps the records of the node it copies", "      c.cache = null;\n", "", true},
}

// TestLazyFieldsDetectsMutants is the negative control of the lazy fields: the parsers of the corpus, with the
// setting on, give the results of the engine and the reads of the script hold, and with the library changed in
// one way each they do not.
func TestLazyFieldsDetectsMutants(t *testing.T) {
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := []codegentest.Case{{Name: "lazy fields", Src: lazyFieldsGrammar, Inputs: lazyFieldsInputs},
		{Name: "operator tuples", Src: lazyFieldsOperatorGrammars[0], Inputs: lazyFieldsOperatorInputs},
		{Name: "operators of a named node type", Src: lazyFieldsOperatorGrammars[1], Inputs: lazyFieldsOperatorInputs}}
	// The fields of a node are in the results of the parsers with source information, which names the captures.
	modes := []common.GenOptions{lazyFieldsOn(common.GenOptions{}), lazyFieldsOn(common.GenOptions{NoLimitControls: true, SourceInfo: true})}
	g, err := parseTest(lazyFieldsGrammar)
	if err != nil {
		t.Fatal(err)
	}
	docOpts := lazyFieldsOn(common.GenOptions{Start: "main", Document: true})
	// runScript runs lazyFieldsScript on the library that mutate changes and reports whether its reads held.
	runScript := func(t *testing.T, mutate func(string) string) bool {
		t.Helper()
		return lazyFieldsScriptHolds(t, g, docOpts, mutate)
	}
	for _, opts := range modes {
		if got := codegentest.TSParsersMismatches(t, node, cases, opts, nil); len(got) != 0 {
			t.Fatalf("the unchanged parsers differ from the engine's results:\n%s", got[0])
		}
	}
	if !runScript(t, nil) {
		t.Fatal("the reads of the script fail on the unchanged library")
	}
	for _, m := range lazyFieldsMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			var found atomic.Bool
			mutate := func(src string) string {
				out := strings.Replace(src, m.old, m.new, 1)
				if out != src {
					found.Store(true)
				}
				return out
			}
			var caught bool
			if m.script {
				caught = !runScript(t, mutate)
			} else {
				for _, opts := range modes {
					caught = caught || len(codegentest.TSParsersMismatches(t, node, cases, opts, mutate)) != 0
				}
			}
			if !found.Load() {
				t.Fatalf("the generated code has no text to change: the control proves nothing")
			}
			if !caught {
				t.Error("the mutant goes unnoticed")
			}
		})
	}
}

// lazyFieldsScriptHolds runs lazyFieldsScript on the Document parser of g, with its code changed by mutate unless
// that is nil, and reports whether the script finished with its reads holding. A script that ends with an error
// other than a failed read fails t.
func lazyFieldsScriptHolds(t *testing.T, g *ast.Grammar, opts common.GenOptions, mutate func(string) string) bool {
	t.Helper()
	script := "import { createDocument, CodePoints, Node, setField } from \"./parser.ts\";\ntry {\n" + lazyFieldsScript + "\n} catch (e) {\n  console.log(\"failed: \" + e.message);\n}\n"
	out := codegentest.RunTSGrammarScriptBundle(t, g, script, opts, func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
		code, err := codegentest.GenerateTSBundle(g, opts)
		if err != nil || mutate == nil {
			return code, err
		}
		return []byte(mutate(string(code))), nil
	})
	out = strings.TrimSpace(out)
	switch {
	case strings.HasPrefix(out, "checked "):
		return true
	case strings.Contains(out, "a second read of fields") || strings.Contains(out, "holds another value") || strings.Contains(out, "a record has the keys"):
		return false
	}
	t.Fatalf("the script ended otherwise: %s", codegentest.Clip(out, 0))
	return false
}
