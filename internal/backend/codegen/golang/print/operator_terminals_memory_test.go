package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// operatorMemoryGrammar is an Operators Rule with one span-valued operator whose action is act.
func operatorMemoryGrammar(act string) string {
	return "type P = { L _; R _ }\nrule main = e !.\nrule e = #operators {\n    operand [0-9]\n    level { infix left \"+\" => " + act + " }\n}\n"
}

// The actions of the memory tests of the setting operator-terminals: one that reads the operator and one
// that does not, which build the same node otherwise.
var operatorMemoryActions = []struct{ pkg, act string }{{"reads", "P{L: $op, R: $rhs}"}, {"unread", "P{L: $lhs, R: $rhs}"}}

// TestOperatorTerminalsGeneratedMemory checks the setting operator-terminals on the generated Go parser,
// Node and typed: the memory that a parse counts (the smallest Memory limit under which it succeeds)
// with the setting on is at most that with it off, and an action that does not read the operator counts
// less than one that does, which builds the same node from the operator: the application builds no node
// for an operator that nothing reads.
func TestOperatorTerminalsGeneratedMemory(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated parsers")
	}
	files := map[string][]byte{"go.mod": []byte(codegentest.GoMod("opmem"))}
	consumer := "package opmem\n\nimport (\n\t\"strings\"\n\t\"testing\"\n"
	var parsers string
	for _, a := range operatorMemoryActions {
		g, err := parseTest(operatorMemoryGrammar(a.act))
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []struct {
			name  string
			noOpt []string
		}{{"on", nil}, {"off", []string{elaborate.OperatorTerminals}}} {
			pkg := a.pkg + s.name
			out, err := codegentest.Generate(t, g, common.GenOptions{Package: pkg, Module: "opmem/" + pkg, Start: "main", Lib: common.LibImport,
				Types: true, NoOpt: s.noOpt})
			if err != nil {
				t.Fatal(err)
			}
			files[pkg+"/parser.go"] = codegentest.MergeGenerated(out)
			consumer += fmt.Sprintf("\t%q\n", "opmem/"+pkg)
			parsers += fmt.Sprintf(`	{%[1]q, func(s string, mem uint64) error {
		_, err := %[1]s.Parse(s, %[1]s.WithLimits(%[1]s.Limits{Compute: %[1]s.Unlimited, Memory: mem}))
		return err
	}, func(s string, mem uint64) error {
		_, err := %[1]s.ParseValue(s, %[1]s.WithLimits(%[1]s.Limits{Compute: %[1]s.Unlimited, Memory: mem}))
		return err
	}},
`, pkg)
		}
	}
	consumer += ")\n\nvar parsers = []struct {\n\tname string\n\tparse, value func(string, uint64) error\n}{\n" + parsers + "}\n" + operatorMemoryConsumer
	files["opmem_test.go"] = []byte(consumer)
	dir := t.TempDir()
	for name, data := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// operatorMemoryConsumer compares the counts of the parsers of TestOperatorTerminalsGeneratedMemory, in
// the order readson, readsoff, unreadon, unreadoff.
const operatorMemoryConsumer = `
// minMemory returns the smallest Memory under which parse succeeds, by bisection: the count of a
// parse only grows, so a parse succeeds exactly when the limit is at least its final count.
func minMemory(t *testing.T, parse func(mem uint64) error) uint64 {
	t.Helper()
	if err := parse(1 << 50); err != nil {
		t.Fatalf("parse with a large limit: %v", err)
	}
	lo, hi := uint64(0), uint64(1<<40)
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if parse(mid) == nil {
			hi = mid
		} else {
			lo = mid
		}
	}
	return hi
}

func TestOperatorMemory(t *testing.T) {
	for _, n := range []int{8, 512} {
		in := "1" + strings.Repeat("+1", n)
		for _, entry := range []string{"Parse", "ParseValue"} {
			var mem [4]uint64
			for k, p := range parsers {
				parse := p.parse
				if entry == "ParseValue" {
					parse = p.value
				}
				mem[k] = minMemory(t, func(m uint64) error { return parse(in, m) })
			}
			t.Logf("%s, %d operators: %v", entry, n, mem)
			for k := 0; k < 4; k += 2 {
				if mem[k] > mem[k+1] {
					t.Errorf("%s, %d operators, %s: memory %d with operator-terminals on, %d off", entry, n, parsers[k].name, mem[k], mem[k+1])
				}
			}
			if n == 512 && mem[2] >= mem[0] {
				t.Errorf("%s, %d operators: memory %d where the action does not read the operator, %d where it does", entry, n, mem[2], mem[0])
			}
		}
	}
}
`
