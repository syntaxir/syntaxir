package print_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// documentContextGrammar grows b at the start of a in the context of a's growth, so that the steps
// of b's growth are kept and compared by value to give equal results one identity. num ends in an
// empty run of blanks, whose node a Document copies when it moves a reused num and builds anew when
// it evaluates one, so that steps compare equal trees made in different parses.
const documentContextGrammar = `rule main = a !.
rule a = b "+" num / num
rule b = a "-" num / num
rule num = [0-9]+ blanks
rule blanks = " "*`

// longNumbersGrammar is documentContextGrammar without num, whose numbers longNumbersText makes 20
// digits long, and longNumbersEdits edits them at the start, the end and the middle.
const longNumbersGrammar = `rule main = a !.
rule a = b "+" num / num
rule b = a "-" num / num`

var longNumbersText = strings.Repeat("1", 20) + "+" + strings.Repeat("2", 20) + "-" + strings.Repeat("3", 20)

var longNumbersEdits = []contextEdit{
	{Start: 0, End: 1, Text: "7"}, {Start: 0, End: 1, Text: "8"}, {Start: 61, End: 62, Text: "9"},
	{Start: 30, End: 30, Text: "5"}, {Start: 30, End: 31, Text: ""},
}

// strictStepsGrammar grows a and b in the contexts of each other's growths, which only the recovery pass
// makes: both recover, in an alternative that never matches, and the strict pass stops at an error
// before them. Their steps hold the results of the pass-independent num, which that pass reads from the
// strict memo. num makes more nodes than the comparison of growing results visits, so it finds two
// steps equal only where they hold one value of num. b grows in its own steps too, so that it is a leader
// beside a, and each step of a grows it again. Results of a growth in a Document are equal only when they
// examined the same range, so each step of b first reads the rest of the text.
const strictStepsGrammar = `rule main = (bad / a ";")* !.
rule bad = "#" #recover(skip="?"+)
rule a = b "+" (num / no) / num
rule b = rest "?" / b "*" [0-9] / a "-" (num / no) / num
rule rest = .+
rule no = "!" #recover(skip="~")
rule num = digit+
rule digit = [0-9] "_"?`

// strictSharedGrammar is strictStepsGrammar with two entries that hold one node: the steps of b take the
// value of num from alias or, once the growth of a holds a seed, from a.
const strictSharedGrammar = `rule main = (bad / a ";")* !.
rule bad = "#" #recover(skip="?"+)
rule a = b "+" (num / no) / num
rule b = rest "?" / b "*" [0-9] / a "-" (num / no) / a / alias
rule rest = .+
rule no = "!" #recover(skip="~")
rule alias = num
rule num = digit+
rule digit = [0-9] "_"?`

// strictSeedsGrammar grows r again at each step of s, both of which only the recovery pass evaluates.
// The steps of r hold the value of big, or that of alias, whose strict entry holds the same node.
const strictSeedsGrammar = `rule main = head s $$
rule head = ("a"* ":") #recover(skip=[^:]* ":")
rule s = r "!" / s "q" u? / alias
rule r = rest "?" / r ("q" / "r") / s "t" / s / big
rule rest = .+
rule u = "!" #recover(skip="?")
rule alias = big
rule big = item+
rule item = [a-z] ","`

// strictPlacesGrammar is strictSharedGrammar whose strict pass reads num before it fails: that moves the
// value of the entry of num and leaves that of alias where an earlier parse stored it, so the recovery
// pass finds one stored value at one distance through copies of different passes and parses.
const strictPlacesGrammar = `rule main = "?"* num "#" / (bad / a ";")* !.
rule bad = "#" #recover(skip="?"+)
rule a = b "+" (num / no) / num
rule b = rest "?" / b "*" [0-9] / a "-" (num / no) / a / alias
rule rest = .+
rule no = "!" #recover(skip="~")
rule alias = num
rule num = digit+
rule digit = [0-9] "_"?`

// plainSharedGrammar is strictSharedGrammar without recovery, whose Documents run one pass: an edit moves
// the entries of num and alias, which hold one node, and one inside a later number drops the growths.
const plainSharedGrammar = `rule main = "?"* (a ";")* !.
rule a = b "+" num / num
rule b = rest "?" / b "*" [0-9] / a "-" num / a / alias
rule rest = .+
rule alias = num
rule num = digit+
rule digit = [0-9] "_"?`

// strictChainGrammar has an item that recovers, so that the recovery pass evaluates it and calls each of its
// rules itself.
var strictChainGrammar = "rule main = item* $$\n" + strings.NewReplacer("rule item = (", "rule item = ((", ") \";\"\n", ") \";\") #recover(skip=[^;]* \";\")\n").Replace(manyEntriesItem())

var plainSharedEdits = []contextEdit{{Start: 0, End: 0, Text: "?"}, {Start: len(strictStepsText) - 1, End: len(strictStepsText), Text: "5"}}

var strictSeedsText = "aa:" + strings.Repeat("b,", 100) + strings.Repeat("q", 8)

var strictStepsText = strings.Repeat("1", 80) + strings.Repeat("*5", 8) + "+" + strings.Repeat("2", 80) + "-" + strings.Repeat("3", 80) + "+" + strings.Repeat("4", 80) + ";"

// strictSharedText is strictStepsText with the operators exchanged: the growth of a starts with its own num,
// so that the steps of b under it hold the value of num from a and from alias.
var strictSharedText = strings.NewReplacer("+", "-", "-", "+").Replace(strictStepsText)

// strictStepsEdits insert the error before the numbers, which moves them, and then edit it. The edit of the last
// number in between drops the growths, but no entry of the first number.
var strictStepsEdits = []contextEdit{
	{Start: 0, End: 0, Text: "?"}, {Start: 0, End: 0, Text: "?"},
	{Start: len(strictStepsText), End: len(strictStepsText) + 1, Text: "5"}, {Start: 1, End: 2, Text: ""},
}

// contextEdit replaces the text from Start to End of a Document with Text, as the edits of
// codegentest.GrowthValuesEdits do.
type contextEdit = struct {
	Start, End int
	Text       string
}

// documentContextEdits edits the text of documentContextGrammar before, inside and after the
// growths, with and without changing its length, and back.
var documentContextEdits = []contextEdit{
	{Start: 0, End: 1, Text: "7"}, {Start: 8, End: 9, Text: "6"}, {Start: 4, End: 4, Text: "8"}, {Start: 0, End: 0, Text: "9"},
	{Start: 2, End: 2, Text: " "}, {Start: 5, End: 6, Text: ""}, {Start: 10, End: 11, Text: "-3"}, {Start: 3, End: 3, Text: "x"},
	{Start: 3, End: 4, Text: ""}, {Start: 0, End: 2, Text: "1"}, {Start: 6, End: 6, Text: "+2-2"},
}

// documentContextScript parses a Document of TEXT, then after each edit of EDITS, and reports for
// each parse its compute units, whether it succeeded, and the results it evaluated and reused.
const documentContextScript = `
{
  const { document } = createDocument(TEXT);
  const out: string[] = [];
  const parse = () => {
    const r = { units: 0 };
    const res = document!.parse({ computeReport: r });
    const s = document!.stats();
    out.push(r.units + " " + (res.error === null) + " " + s.evaluated + " " + s.reused);
  };
  parse();
  for (const [start, end, text] of EDITS as [number, number, string][]) {
    const err = document!.edit(start, end, text);
    if (err !== null) throw err;
    parse();
  }
  console.log(out.join("\n"));
}
`

// TestTSDocumentContextUnitsAgreeWithEngine holds TypeScript Documents whose results grow in the
// contexts of other growths to the engine's Documents over a series of edits: each parse counts the
// same compute units and evaluates and reuses as many results. The units of a parse depend on which
// step results the comparison finds equal: in the strict cases, a recovery pass must read one value for
// each value of the strict pass that an edit moved, and the mutant that moves it at each read counts
// other units. In the places cases the passes read it through entries that took different edits. In the
// plain case the one pass of a Document that cannot recover moves the two entries of a value. In the
// chain case the strict memo holds more entries at a position than the recovery pass compares: the mutant
// that compares the whole chain finds them all. The cases with long numbers put runs of 16 digits or more,
// which a parse records, into the steps. TestLibNodesEqualComparesValues holds the comparison itself.
func TestTSDocumentContextUnitsAgreeWithEngine(t *testing.T) {
	node := tooltest.RequireNode(t)
	for _, c := range []struct {
		name, grammar, text string
		edits               []contextEdit
		mutant              func(string) string // a change of the parser whose units differ, or nil
	}{
		{"moved", documentContextGrammar, "1+2-3+4-5+6", documentContextEdits, nil},
		{"values", codegentest.GrowthValuesGrammar, codegentest.GrowthValuesText, codegentest.GrowthValuesEdits, nil},
		{"scan", longNumbersGrammar + "\nrule num = [0-9]+", longNumbersText, longNumbersEdits, nil},
		{"run", longNumbersGrammar + "\nrule num = digit+\nrule digit = [0-9]", longNumbersText, longNumbersEdits, nil},
		{"strict", strictStepsGrammar, strictStepsText, strictStepsEdits, movesEachRead},
		{"strict shared", strictSharedGrammar, strictSharedText, strictStepsEdits, movesEachRead},
		{"strict places, distances", strictPlacesGrammar, strictSharedText, strictStepsEdits, replaceOnce("this.distance = at.distance + this.shift;", "this.distance = this.shift;")},
		{"strict places, passes", strictPlacesGrammar, strictSharedText, strictStepsEdits, replaceOnce("x.id === y.id && x.distance === y.distance", "false")},
		{"plain shared", plainSharedGrammar, strictSharedText, plainSharedEdits, movesEachRead},
		{"strict chain", strictChainGrammar, "x?39.;x!0.;x;", []contextEdit{{Start: 0, End: 1, Text: "x"}},
			replaceOnce("for (let n = 0; e !== null && n < memoScan; e = e.next, n++) {", "for (; e !== null; e = e.next) {")},
		{"strict seeds", strictSeedsGrammar, strictSeedsText, []contextEdit{{Start: 1, End: 1, Text: "1"}}, movesEachRead},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, err := parseTest(c.grammar)
			if err != nil {
				t.Fatal(err)
			}
			prog := mustCompile(t, c.grammar)
			d, err := prog.NewDocumentWith("main", c.text, engine.ParseOptions{})
			if err != nil {
				t.Fatal(err)
			}
			var want []string
			for i := 0; i <= len(c.edits); i++ {
				if i > 0 {
					e := c.edits[i-1]
					if err := d.Edit(e.Start, e.End, e.Text); err != nil {
						t.Fatal(err)
					}
				}
				var units uint64
				o := d.ParseDefaults()
				o.ComputeReport = &units
				_, err := d.ParseWith(o)
				s := d.Stats()
				want = append(want, fmt.Sprintf("%d %v %d %d", units, err == nil, s.Evaluated, s.Reused))
			}
			text, err := json.Marshal(c.text)
			if err != nil {
				t.Fatal(err)
			}
			var edits []any
			for _, e := range c.edits {
				edits = append(edits, []any{e.Start, e.End, e.Text})
			}
			quoted, err := json.Marshal(edits)
			if err != nil {
				t.Fatal(err)
			}
			script := strings.NewReplacer("TEXT", string(text), "EDITS", string(quoted)).Replace(documentContextScript)
			run := func(mutate func(string) string) string {
				code, err := codegentest.GenerateTSBundle(g, common.GenOptions{Start: "main", Document: true})
				if err != nil {
					t.Fatal(err)
				}
				src := string(code)
				if mutate != nil {
					if src = mutate(src); src == string(code) {
						t.Fatal("the mutation changes nothing")
					}
				}
				dir := t.TempDir()
				for name, content := range map[string]string{"package.json": `{"type": "module"}`, "parser.ts": src + script, "main.ts": `import "./parser.ts";` + "\n"} {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				out, _ := tooltest.NodeCombinedOutput(t, node, dir, "main.ts")
				return strings.TrimSpace(string(out))
			}
			w := strings.Join(want, "\n")
			if got := run(nil); got != w {
				t.Fatalf("Document parses:\n%s\nwant the engine's\n%s", codegentest.Clip(got, 0), w)
			}
			if c.mutant != nil && run(c.mutant) == w {
				t.Error("the mutant gives the engine's units")
			}
		})
	}
}
