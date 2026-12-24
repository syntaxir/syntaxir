//go:build sxir_long

package print_test

import (
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// typedConversionMutants each break one step of the conversion of typed TypeScript values (astConvert
// of the generated parser.ts), one row of the TypeScript table of typed values or more.
var typedConversionMutants = []struct{ name, from, to string }{
	{"an int converts as zero", `case "int": return isInt(v) ? v : 0;`, `case "int": return 0;`},
	{"a string gains a character", `case "string": return typeof v === "string" ? v : "";`, `case "string": return typeof v === "string" ? v + "?" : "";`},
	{"a list converts its elements in reverse", `array[i] = get(astKid(work.node, i), recipe.elem!);`, `array[work.node.children.length - 1 - i] = get(astKid(work.node, i), recipe.elem!);`},
	{"a tuple converts its elements as absent", `array[i] = get(astKid(work.node, i), recipe.elems![i]!);`, `array[i] = get(null, recipe.elems![i]!);`},
	{"a node starts one position late", `start: v.start, end: v.end, value: null }`, `start: v.start + 1, end: v.end, value: null }`},
	{"a string node loses its text", `if (recipe.mode === "text") obj["value"] = n.text;`, `if (recipe.mode === "text") obj["value"] = "";`},
	{"a struct field converts as absent", `obj[f.name] = get(work.node.field(f.name), f.repr);`, `obj[f.name] = get(null, f.repr);`},
	{"a recovered value loses its message", `obj["message"] = typeof msg === "string" ? msg : "";`, `obj["message"] = "";`},
	{"a missing value loses what it expects", `obj["expected"] = typeof expected === "string" ? expected : "";`, `obj["expected"] = "";`},
	{"an absent option of an int converts as zero", `case "optint": return isInt(v) ? v : null;`, `case "optint": return isInt(v) ? v : 0;`},
	{"an absent option of a string converts as empty", `case "optstring": return typeof v === "string" ? v : null;`, `case "optstring": return typeof v === "string" ? v : "";`},
	{"an absent option of a bool converts as false", `case "optbool": return typeof v === "boolean" ? v : null;`, `case "optbool": return typeof v === "boolean" ? v : false;`},
	{"an unset tuple converts as null", `if (recipe.kind !== "tuple") return null;
        step();
        return recipe.elems!.map(e => get(null, e));`, `return null;`},
	{"a join converts no member", `const next = recipe.members!.get(v.type);`, `const next = recipe.members!.get("");`},
}

// typedPublicationMutants each break one step of the direct route of typed TypeScript values: the
// publication of the typed library's values (TParser.tpub of typed.ts) or the finishing of the values
// the rule functions of the typed tables make.
var typedPublicationMutants = []struct{ name, from, to string }{
	{"an int publishes as zero", `case "int": return isInt(v) ? v : 0;`, `case "int": return 0;`},
	{"a list publishes its elements in reverse", `array[i] = this.tget(kids[i] ?? null, recipe.elem!);`, `array[kids.length - 1 - i] = this.tget(kids[i] ?? null, recipe.elem!);`},
	{"a tuple publishes its elements as absent", `array[i] = this.tget(kids[i] ?? null, recipe.elems![i]!);`, `array[i] = this.tget(null, recipe.elems![i]!);`},
	{"a node starts one position late", `{ type: recipe.type ?? name, start: v.start, end: v.end, value: null }`, `{ type: recipe.type ?? name, start: v.start + 1, end: v.end, value: null }`},
	{"a string node loses its text", `if (recipe.mode === "text") obj.value = ttext(n);`, `if (recipe.mode === "text") obj.value = "";`},
	{"a recovered value loses its message", `out = { type: "error", start: v.start, end: v.end, message: v.message };`, `out = { type: "error", start: v.start, end: v.end, message: "" };`},
	{"a missing value loses what it expects", `expected: v.expected, message: v.message };`, `expected: "", message: v.message };`},
	{"a join publishes no member", `const next = recipe.members!.get(tname(v));`, `const next = recipe.members!.get("");`},
	{"a value publishes by the first recipe it met", `if (v.pubId === id) return v.pub;`, `if (v.pubId >= 0) return v.pub;`},
	{"a struct an action made keeps its own range", `tsetSpan(v, this.start, this.end);`, `void tsetSpan;`},
	{"a converted result keeps the type of its body", `(v as TMatch | TSeq).nt = t;`, `void t;`},
}

// TestTypedValuesDetectBrokenConversion is the negative control of TestTypedValuesMatchEngine: on the
// first grammar that converts types of each row of the TypeScript table of typed values, each mutant
// of typedConversionMutants on the route that converts the Node results, and each of
// typedPublicationMutants on the direct route, whose text must occur, must make a typed value differ
// from the engine's, and the unchanged parsers must not.
func TestTypedValuesDetectBrokenConversion(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	t.Parallel()
	node := tooltest.RequireNode(t)
	cases := codegentest.TSTypedRows.Cover(t, typedTSCases(t))
	for _, route := range []struct {
		name    string
		opts    common.GenOptions
		mutants []struct{ name, from, to string }
	}{{"convert", codegentest.ConvertRoute(), typedConversionMutants}, {"direct", common.GenOptions{}, typedPublicationMutants}} {
		t.Run(route.name, func(t *testing.T) {
			// The control passes the identity as its mutation, which skips the type check of the
			// generated files: TestTypedValuesMatchEngine runs it.
			if got := typedValuesMismatches(t, node, cases, route.opts, func(code string) string { return code }); len(got) != 0 {
				t.Fatalf("control: the unchanged parsers differ:\n%s", strings.Join(got, "\n"))
			}
			for _, m := range route.mutants {
				t.Run(m.name, func(t *testing.T) {
					var hits atomic.Int64
					got := typedValuesMismatches(t, node, cases, route.opts, func(code string) string {
						if strings.Contains(code, m.from) {
							hits.Add(1)
						}
						return strings.ReplaceAll(code, m.from, m.to)
					})
					if hits.Load() == 0 {
						t.Fatalf("no generated file has %q", m.from)
					}
					values := 0
					for _, g := range got {
						if strings.Contains(g, ": typed value") {
							values++
						}
					}
					if values == 0 {
						t.Errorf("no typed value differs from the engine's; mismatches:\n%s", strings.Join(got, "\n"))
					}
					t.Logf("%d of %d mismatches in typed values", values, len(got))
				})
			}
		})
	}
}
