package print_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// A generated Go parser with limit controls counts the compute units of the logical events of each
// element of its input ("Compute Units" in spec/runtime/parsing.md): the calls, the input that
// terminals advance over, the elements that list built-ins visit and build, and the bytes of the
// strings that len measures. Each grammar adds one
// element to the input at a time, and the least compute limit under which the parse finishes has to
// grow by the same step at every size: the units of one element. The step is pinned exactly, so a
// count that is lost or added for a call, a character or a value changes it.
func TestGeneratedGoChargesEachElement(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated consumers")
	}
	cases := []struct {
		pkg, src, before, unit, after string
		step                          uint64
	}{
		{"repeat", `rule main = ("a" "b")* $$`, "", "ab", "", 2},
		{"scan", `rule main = [a-z]* $$`, "", "a", "", 1},
		{"call", "rule main = item* $$\nrule item = \"a\"", "", "a", "", 2},
		{"capturecall", "rule main = item* $$\nrule item = x:\"a\" {len(text($x)) == 1}", "", "a", "", 3},
		{"projected", "type L = { N int }\nrule main = xs:(-\",\" r:x)* $$ => L{N: len(map($xs, (e) => e.$r))}\nrule x = [a-z] #atomic", "", ",a", "", 5},
		{"prefix", "rule main = expr $$\nrule expr = #operators {\n    operand \"a\"\n    level {\n        infix left \"+\"\n    }\n    level {\n        prefix \"-\"\n    }\n}", "", "-", "a", 1},
		// One more "+a" of a left-associative infix is 2 units, both of them input that a terminal
		// advances over: the right operand of the "+" before it, parsed with only tighter operators
		// allowed, matches its operand "a" (1) and then selects the next operator, "+" (1), which it
		// rejects only after the selection, since an operator is selected before precedence is
		// considered (Operator selection, spec/language/operators-rule.md). That right operand ends
		// before the "+", and the loop of the expression takes the selection from the carry of the
		// activation instead of selecting it again (Expressions That Repeat Cost,
		// spec/runtime/parsing.md). The operators, the operand and the selections count nothing more,
		// and the expression calls no rule for its operands.
		{"infix", "rule main = expr $$\nrule expr = #operators {\n    operand \"a\"\n    level {\n        infix left \"+\"\n    }\n}", "a", "+a", "", 2},
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoMod("fixture")), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.pkg, err)
		}
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: c.pkg, Start: "main"})
		if err != nil {
			t.Fatalf("%s: %v", c.pkg, err)
		}
		consumer := "package " + c.pkg + "\n\nimport \"testing\"\n\nfunc TestChargesEachElement(t *testing.T) { chargesEachElement(t, " +
			`"` + c.before + `", "` + c.unit + `", "` + c.after + `", ` + strconv.FormatUint(c.step, 10) + `, func(text string, budget uint64) error { _, err := Parse(text, WithLimits(Limits{Compute: budget})); return err }) }` + "\n"
		for name, source := range map[string]string{"parser.go": string(code), "parser_test.go": consumer, "bound_test.go": generatedGoUnitBoundHelper(c.pkg)} {
			path := filepath.Join(dir, c.pkg, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS="+os.Getenv("GOFLAGS"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generated charges: %v\n%s", err, out)
	}
}

func generatedGoUnitBoundHelper(pkg string) string {
	return "package " + pkg + `

import (
	"errors"
	"strings"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

func chargesEachElement(t *testing.T, before, unit, after string, want uint64, parse func(text string, budget uint64) error) {
	least := func(k int) uint64 {
		text := before + strings.Repeat(unit, k) + after
		finishes := func(budget uint64) bool {
			err := parse(text, budget)
			var le *sxirruntime.LimitError
			if errors.As(err, &le) && le.Kind == sxirruntime.LimitCompute {
				return false
			}
			if err != nil {
				t.Fatalf("parse %q: %v", text, err)
			}
			return true
		}
		lo, hi := uint64(0), uint64(1)
		for !finishes(hi) {
			lo, hi = hi, hi*2
		}
		for hi-lo > 1 {
			if mid := lo + (hi-lo)/2; finishes(mid) {
				hi = mid
			} else {
				lo = mid
			}
		}
		return hi
	}
	var steps []uint64
	for k := 8; k <= 11; k++ {
		steps = append(steps, least(k+1)-least(k))
	}
	for _, step := range steps {
		if step != want {
			t.Fatalf("one more element costs %v units at 9 to 12 elements, want %d", steps, want)
		}
	}
}
`
}
