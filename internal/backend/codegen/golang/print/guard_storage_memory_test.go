package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// guardStorageGrammars have an alternative whose guard skips a sequence that builds its value: the
// evaluation of the alternative fails at the first item of the sequence, before the sequence takes
// the storage of its elements. In the first the sequence is the body of a called rule, so that the
// skip also leaves out a call; in the second it is the alternative itself.
var guardStorageGrammars = []string{`rule main = item* !.
rule item = pair / "b"
rule pair = "x" "y"
`, `rule main = item* !.
rule item = "x" "y" / "b"
`}

// TestGuardsTakeNoStorageGenerated checks on the generated Go parser, untyped and typed, that a skip
// by a guard leaves the memory count of the evaluation (record 095): the smallest Memory limit under
// which a parse succeeds is equal with the pass guards on and off. A sequence that took the storage
// of its elements before its first item would count it for every failed attempt with the guards off
// and for none with them on.
func TestGuardsTakeNoStorageGenerated(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated parsers")
	}
	files := map[string][]byte{"go.mod": []byte(codegentest.GoMod("guardmem"))}
	consumer := "package guardmem\n\nimport (\n\t\"strings\"\n\t\"testing\"\n"
	var parsers string
	for k, src := range guardStorageGrammars {
		g, err := parseTest(src)
		if err != nil {
			t.Fatal(err)
		}
		for _, typed := range []bool{false, true} {
			for _, s := range []struct {
				name  string
				noOpt []string
			}{{"on", nil}, {"off", []string{"guards"}}} {
				pkg := fmt.Sprintf("p%d%s%v", k, s.name, typed)
				out, err := codegentest.Generate(t, g, common.GenOptions{Package: pkg, Module: "guardmem/" + pkg, Start: "main", Lib: common.LibImport,
					Types: typed, NoOpt: s.noOpt})
				if err != nil {
					t.Fatal(err)
				}
				files[pkg+"/parser.go"] = codegentest.MergeGenerated(out)
				consumer += fmt.Sprintf("\t%q\n", "guardmem/"+pkg)
				parsers += fmt.Sprintf(`	{%[1]q, func(s string, mem uint64) error {
		_, err := %[1]s.Parse(s, %[1]s.WithLimits(%[1]s.Limits{Compute: %[1]s.Unlimited, Memory: mem}))
		return err
	}},
`, pkg)
			}
		}
	}
	consumer += ")\n\nvar parsers = []struct {\n\tname string\n\tparse func(string, uint64) error\n}{\n" + parsers + "}\n" + guardStorageConsumer
	files["guardmem_test.go"] = []byte(consumer)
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

// guardStorageConsumer compares the counts of the parsers of TestGuardsTakeNoStorageGenerated, in pairs
// of the guards on and off.
const guardStorageConsumer = `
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

func TestGuardMemory(t *testing.T) {
	in := "xy" + strings.Repeat("b", 4000)
	for k := 0; k < len(parsers); k += 2 {
		on := minMemory(t, func(m uint64) error { return parsers[k].parse(in, m) })
		off := minMemory(t, func(m uint64) error { return parsers[k+1].parse(in, m) })
		if on != off {
			t.Errorf("%s: memory %d with the guards, %d without", parsers[k].name, on, off)
		}
	}
}
`
