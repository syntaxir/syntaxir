package print_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// The readers of the lists of the keyed run's walks in the generated TypeScript parser. Each item of
// keyedReadGrammar looks ahead at the rest of the input, a list of n-i elements for the item i, and reads it
// once: an index, a conversion to a named node type, the Value member, or the type name of a failed cast.
// Each read takes constant work, so a reader that materializes the whole list instead makes the parse
// quadratic in n with linear units, and its memory is not counted. The probe counts the children that
// the parse materializes (tsMaterializeMain); the readers must materialize none, and a mutant that reads
// the children instead must be rejected by its growth.

// keyedReadGrammar is the keyed run of a^n whose items read their lookahead list with the action body.
func keyedReadGrammar(body string) string {
	return "type L = node[_]\nrule main = item* $$\nrule item = &(t:tail) e => " + body +
		"\nrule tail = e*\nrule e = c:\"a\"\n"
}

// keyedReadCastGrammar fails the cast of the lookahead list of the item 32 elements before the end, whose type
// name the message of the error names: the look rule's value is a list or an int, so the cast is checked at
// run time. The earlier items, whose casts pass, make the run site of tail hot, so the failed list is a list
// of the walks, not a list that a cold walk builds as an array.
const keyedReadCastGrammar = "rule main = item* $$\nrule item = &(x:look) e => $x.(int)\n" +
	"rule look = (t:tail ?{ len($t) == 32 } => $t) / (t:tail => 1)\nrule tail = e*\nrule e = c:\"a\"\n"

// elementReader is one reader of the walks' lists: its grammar, the error the parse must end with ("" for
// none), and the mutant that makes the reader materialize the list.
type elementReader struct {
	grammar string
	err     string
	mutant  mutanttest.Edit
}

const tsLibFile = "internal/backend/codegen/typescript/lib/lib.ts"

var elementReaders = map[string]elementReader{
	// seq.items, which index, len, concat, map, filter and the folds read.
	"index": {grammar: keyedReadGrammar("$t[0]"), mutant: mutanttest.Edit{File: tsLibFile,
		Old: "    return [nodeItems(x), true];", New: "    return [x.children, true];"}},
	// retypeNode, the conversion of a node to a named node type.
	"retype": {grammar: keyedReadGrammar("L{$t.(node[_])}"), mutant: mutanttest.Edit{File: tsLibFile,
		Old: "  const kids = v.kids === null ? noNodes : isFresh(v) ? v.kids.slice() : v.kids;",
		New: "  const kids = isFresh(v) ? v.children.slice() : v.children;"}},
	// nodeValue, the Value member of a node.
	"value": {grammar: keyedReadGrammar("len($t.Value)"), mutant: mutanttest.Edit{File: tsLibFile,
		Old: `"", n.start, n.end, "", n.kids ?? noNodes, noFields, false, false);`,
		New: `"", n.start, n.end, "", n.children, noFields, false, false);`}},
	// typeName, the type name in the message of an action error.
	"typename": {grammar: keyedReadCastGrammar, err: "cannot cast node[[]_] to int", mutant: mutanttest.Edit{File: tsLibFile,
		Old: "valueTypeName(nodeShape(v), v.type, v.childCount);", New: "valueTypeName(nodeShape(v), v.type, v.children.length);"}},
}

var elementReaderNames = []string{"index", "retype", "value", "typename"}

// elementReadRejection names what the reports of the reader r violate: an error other than the one it
// must end with, or a child materialized; "" when none is violated.
func elementReadRejection(r elementReader, reports []tsMaterialize, sizes []int) string {
	for i, rep := range reports {
		switch {
		case r.err == "" && rep.Err != "":
			return fmt.Sprintf("n=%d: %s", sizes[i], rep.Err)
		case r.err != "" && !strings.Contains(rep.Err, r.err):
			return fmt.Sprintf("n=%d: error %q, want %q", sizes[i], rep.Err, r.err)
		case rep.Materialized != 0:
			return fmt.Sprintf("n=%d: %d children materialized (must be 0)", sizes[i], rep.Materialized)
		}
	}
	return ""
}

// TestTSElementReadsMaterializeNothing checks that the readers of the keyed run's lists read them without
// materializing a child, in a Document parse and in a plain one, so that the parse stays linear.
func TestTSElementReadsMaterializeNothing(t *testing.T) {
	node := tooltest.RequireNode(t)
	sizes := codegentest.SuffixWalkSizes
	for _, name := range elementReaderNames {
		r := elementReaders[name]
		for _, mode := range []string{"document", "plain"} {
			t.Run(name+"/"+mode, func(t *testing.T) {
				reports := runTSMaterializeIn(t, node, r.grammar, aInputs(sizes), mode)
				if reject := elementReadRejection(r, reports, sizes); reject != "" {
					t.Fatal(reject)
				}
			})
		}
	}
}

// TestTSElementReadsMutantsRejected checks that the reader checks are not vacuous: each mutant reads the
// children of the lists it is given. The growing readers must materialize a quadratic number of children
// (more than n(n-1)/4 at the largest n, which a linear count of at most 2n cannot reach), and the failed
// cast, which reads one list, must materialize it.
func TestTSElementReadsMutantsRejected(t *testing.T) {
	node := tooltest.RequireNode(t)
	sizes := codegentest.SuffixWalkSizes
	for _, name := range elementReaderNames {
		r := elementReaders[name]
		t.Run(name, func(t *testing.T) {
			data, err := json.Marshal(r.mutant)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv(codegentest.TSLibPatchEnv, string(data))
			reports := runTSMaterializeIn(t, node, r.grammar, aInputs(sizes), "plain")
			last := len(sizes) - 1
			n, got := sizes[last], reports[last]
			t.Logf("materialized at n=%v: %v", sizes, materializedCounts(reports))
			if r.err != "" {
				if !strings.Contains(got.Err, r.err) || got.Materialized == 0 {
					t.Fatalf("the mutant passed the check: error %q, %d children materialized", got.Err, got.Materialized)
				}
				return
			}
			if got.Err != "" {
				t.Fatalf("n=%d: the mutant failed for another reason than its cost: %s", n, got.Err)
			}
			if got.Materialized <= n*(n-1)/4 {
				t.Fatalf("n=%d: the mutant materialized %d children, not quadratic in n", n, got.Materialized)
			}
		})
	}
}

// materializedCounts returns the children materialized of each report.
func materializedCounts(reports []tsMaterialize) []int {
	out := make([]int, len(reports))
	for i, r := range reports {
		out[i] = r.Materialized
	}
	return out
}
