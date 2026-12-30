//go:build sxir_long

package examinedref_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// referenceMutant breaks one rule of the reference or of its comparison: in file, it replaces the
// only copy of old with new. The test run must then fail: run names the test that must notice it.
type referenceMutant struct {
	name, file, old, new, run string
}

// The rules of the reference fail TestExaminedOracle on the shapes, where the engine disagrees with the
// broken rule; the rules of the comparison fail its own tests, which give it reported calls it must
// reject.
var referenceMutants = []referenceMutant{
	{name: "a matched character of a literal examines nothing", file: "evaluate.go", run: "oracle",
		old: "\t\th = maxInt(h, ch)\n\t\tif !ok {\n\t\t\treturn failed(st, h, false)",
		new: "\t\tif !ok {\n\t\t\th = maxInt(h, ch)\n\t\t\treturn failed(st, h, false)"},
	{name: "the end of the input examines no slot", file: "evaluate.go", run: "oracle",
		old: "\tcase *ast.EndInput:\n\t\th := examine(pos, pos)", new: "\tcase *ast.EndInput:\n\t\th := pos"},
	{name: "a positive lookahead forgets what it examined", file: "evaluate.go", run: "oracle",
		old: "return outcome{matched: true, end: pos, h: o.h, vars: o.vars", new: "return outcome{matched: true, end: pos, h: pos, vars: o.vars"},
	{name: "reading a growth examines nothing", file: "evaluate.go", run: "oracle",
		old: "o := outcome{matched: g.matched, end: pos, h: g.examined,", new: "o := outcome{matched: g.matched, end: pos, h: pos,"},
	{name: "a growth stops after its first step", file: "evaluate.go", run: "oracle",
		old: "\t\tif !g.reentered {\n", new: "\t\tif true {\n"},
	{name: "a choice ignores a cut", file: "evaluate.go", run: "oracle",
		old: "\t\t\tif o.cut {\n\t\t\t\tbreak\n\t\t\t}\n\t\t}\n\t\treturn failed(st, h, false)",
		new: "\t\t}\n\t\treturn failed(st, h, false)"},
	{name: "a recovery forgets what its skip examined", file: "evaluate.go", run: "oracle",
		old: "h := maxInt(o.h, s.h)", new: "h := o.h"},
	{name: "a token is inserted inside a lookahead", file: "evaluate.go", run: "oracle",
		old: "!ev.opts.MissingTokens || st.look ||", new: "!ev.opts.MissingTokens ||"},
	{name: "decoding a byte examines only that byte", file: "input.go", run: "oracle",
		old: "\t\t\tif c < lo || c > hi {\n\t\t\t\treturn utf8.RuneError, pos + 1, i + 1, true",
		new: "\t\t\tif c < lo || c > hi {\n\t\t\t\treturn utf8.RuneError, pos + 1, pos + 1, true"},
	{name: "the first operator part that matches is selected", file: "operators.go", run: "oracle",
		old: "if matched && (best == nil || o.end > best.after.pos) {", new: "if matched && best == nil {"},
	// Associativity and the bound of the last step have no mutant here: the right operand's own loop
	// applies every operator that binds tighter before the outer loop sees it, so breaking either
	// changes the shape of the value, which no reported exit carries. Every input of up to four tokens
	// of the operator shapes gives the same exits with either rule broken.
	{name: "a non-associative operator chains", file: "operators.go", run: "oracle",
		old: "a.part.op.Assoc == ast.AssocNone && level == lastNone", new: "false && level == lastNone"},
	{name: "the last rule of a cycle leads it", file: "facts.go", run: "oracle",
		old: "\t\t\tif onCycle[name] {\n\t\t\t\tcandidate = name\n\t\t\t\tbreak\n\t\t\t}",
		new: "\t\t\tif onCycle[name] {\n\t\t\t\tcandidate = name\n\t\t\t}"},
	{name: "a hidden rule is declared before its holder", file: "rules.go", run: "oracle",
		old: "\t\trs.add(r)\n\t\tfor _, h := range l.hidden {\n\t\t\th.ops, h.fold = operatorsOf(h.body)\n\t\t\trs.add(h)\n\t\t}",
		new: "\t\tfor _, h := range l.hidden {\n\t\t\th.ops, h.fold = operatorsOf(h.body)\n\t\t\trs.add(h)\n\t\t}\n\t\trs.add(r)"},
	{name: "an iteration is a tuple only when it captures", file: "evaluate.go", run: "oracle",
		old: "\tcase scopeCaptures(body):\n", new: "\tcase caps != nil:\n"},
	{name: "the values of hidden rules are decided in one pass", file: "shape.go", run: "oracle",
		old: "\t\t\t\tset[name] = true\n\t\t\t\tchanged = true\n", new: "\t\t\t\tset[name] = true\n"},
	{name: "a rule's action is not run", file: "values.go", run: "oracle",
		old: "\tv, err := (&actionEnv{ev: ev, vars: vars, caps: caps}).eval(act)\n", new: "\tvar v value\n\tvar err error\n"},
	{name: "an unset field reads as nil", file: "values.go", run: "oracle",
		old: "\t\t\treturn a.ev.zeroValue(t)\n", new: "\t\t\t_ = t\n\t\t\treturn nil, nil\n"},
	{name: "a cast to a struct type admits every struct", file: "values.go", run: "oracle",
		old: "return ok && sv.typ == t.Name, nil", new: "return ok || sv == nil, nil"},
	{name: "a cast does not resolve a type alias", file: "values.go", run: "oracle",
		old: "\t\tif alias, ok := a.ev.aliases[t.Name]; ok {\n\t\t\treturn a.fits(v, alias)", new: "\t\tif alias, ok := a.ev.aliases[t.Name]; ok && false {\n\t\t\treturn a.fits(v, alias)"},
	{name: "a conversion keeps the node's name", file: "values.go", run: "oracle",
		old: "\tc.name = x.Type\n", new: "\t_ = x.Type\n"},
	{name: "an operator's action does not read its operands", file: "operators.go", run: "oracle",
		old: "\t\tfor c := n.caps; c != nil; c = c.next {", new: "\t\tfor c := n.caps; c != nil && false; c = c.next {"},
	{name: "a lambda parameter is read as a capture", file: "values.go", run: "oracle",
		old: "\t\tif x.Param {\n", new: "\t\tif x.Param && false {\n"},
	{name: "a runtime error of an action goes unrecorded", file: "values.go", run: "oracle",
		old: "\t\tev.actionErrors = append(ev.actionErrors, len(ev.exits))\n", new: "\t\t_ = ev\n"},
	{name: "the comparison ignores the examined end", file: "compare.go", run: "compare",
		old: "case !want[outcomeOf{o.Matched, o.End, o.Examined}]:", new: "case !want[outcomeOf{o.Matched, o.End, 0}] && false:"},
	{name: "the comparison accepts calls the reference does not make", file: "compare.go", run: "compare",
		old: "\t\tcase !ok:\n\t\t\tdiffs = append(", new: "\t\tcase !ok:\n\t\t\tcontinue\n\t\t\tdiffs = append("},
	{name: "the comparison accepts any skipped call", file: "compare.go", run: "compare",
		old: "\t\t\tif !evaluatedFails[k] {", new: "\t\t\tif false {"},
	{name: "the comparison accepts a skipped leader call by its seed", file: "compare.go", run: "compare",
		old: "\t\tif !x.Matched && !x.Growing {", new: "\t\tif !x.Matched {"},
	{name: "the comparison accepts any abort", file: "compare.go", run: "compare",
		old: "\tif !res.ActionFailed() {\n", new: "\tif false {\n"},
	{name: "the comparison accepts an abort before the failing action", file: "compare.go", run: "compare",
		old: "diffs := append(CompareCalls(exits[:k], observed), lastCall(exits[:k], observed)...)",
		new: "diffs := CompareCalls(exits[:k], observed)"},
	{name: "the comparison accepts calls after the failing action", file: "compare.go", run: "compare",
		old: "diffs := append(CompareCalls(exits[:k], observed),", new: "diffs := append(CompareCalls(exits, observed),"},
	{name: "a parse that runs every action may abort at any failure", file: "compare.go", run: "compare",
		old: "\t\tpoints = points[:1]\n", new: "\t\t_ = points\n"},
	{name: "a parse that runs every action may complete when one fails", file: "compare.go", run: "compare",
		old: "\t\tif actions == EveryAction && res.ActionFailed() {\n", new: "\t\tif false {\n"},
	{name: "the start call is not compared", file: "compare.go", run: "compare",
		old: "if o.Matched != res.Matched || o.End != res.End || o.Examined != res.Examined {", new: "if false {"},
}

// TestReferenceMutants checks that the oracle notices a broken rule of the reference, and that the
// comparison's tests notice a comparison that lets differences through: each mutant, applied with an
// overlay, must make its test run fail. A mutant of the reference must fail a shape that the oracle
// passes without it, so that a shape on which a producer still differs does not hide a mutant.
func TestReferenceMutants(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the oracle once per mutant")
	}
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	baseOut, err := runOracle(dir, "")
	baseline := failedOracleCases(baseOut)
	if err != nil && len(baseline) == 0 {
		t.Fatalf("the oracle fails to run without a mutant:\n%s", mutantTail(baseOut))
	}
	compare := &mutanttest.Tests{Dir: dir, Env: shapesEnv(), Pkg: ".", Names: []string{"TestCompare(Calls|Parse)"}, Args: []string{"-tags", "sxir_long"}}
	compare.Check(t)
	for _, m := range referenceMutants {
		t.Run(m.name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join(dir, m.file))
			if err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(string(src), m.old); n != 1 {
				t.Fatalf("%d copies of the mutated code in %s, want 1", n, m.file)
			}
			tmp := t.TempDir()
			mutated := filepath.Join(tmp, m.file)
			if err := os.WriteFile(mutated, []byte(strings.Replace(string(src), m.old, m.new, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			overlay, _ := json.Marshal(map[string]map[string]string{"Replace": {filepath.Join(dir, m.file): mutated}})
			overlayFile := filepath.Join(tmp, "overlay.json")
			if err := os.WriteFile(overlayFile, overlay, 0o644); err != nil {
				t.Fatal(err)
			}
			if m.run == "compare" {
				out, err := compare.Mutated(t, overlayFile).CombinedOutput()
				if err == nil || !strings.Contains(string(out), "--- FAIL: TestCompare") {
					t.Fatalf("the comparison's tests do not fail:\n%s", mutantTail(out))
				}
				return
			}
			out, _ := runOracle(dir, overlayFile)
			for name := range failedOracleCases(out) {
				if !baseline[name] {
					return
				}
			}
			t.Fatalf("no shape fails that passes without the mutant:\n%s", mutantTail(out))
		})
	}
}

// runOracle runs the oracle on the shapes, with the overlay if it is not empty. A producer may differ from the
// reference on a shape without a mutant, so the oracle is no mutanttest.Tests, which must pass: the verdict takes the
// shapes that fail with the mutant and not without it.
func runOracle(dir, overlay string) ([]byte, error) {
	args := []string{"test", "-count=1", "-tags", "sxir_long", "-run", "^TestExaminedOracle$"}
	if overlay != "" {
		args = append(args, "-overlay", overlay)
	}
	cmd := childexec.Command("go", append(args, ".")...)
	cmd.Dir = dir
	cmd.Env = shapesEnv()
	return cmd.CombinedOutput()
}

// shapesEnv is the environment of the runs with a mutant, which take the shapes alone.
func shapesEnv() []string { return append(os.Environ(), shapesOnly+"=1", "GOTOOLCHAIN=local") }

// failedOracleCases are the shapes that a run of TestExaminedOracle reports as failing.
func failedOracleCases(out []byte) map[string]bool {
	const prefix = "--- FAIL: TestExaminedOracle/cases/"
	failed := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		if _, rest, ok := strings.Cut(line, prefix); ok {
			name, _, _ := strings.Cut(rest, " ")
			failed[name] = true
		}
	}
	return failed
}

// mutantTail is the end of a test run's output.
func mutantTail(out []byte) string {
	s := string(out)
	if len(s) > 4000 {
		s = "..." + s[len(s)-4000:]
	}
	return s
}
