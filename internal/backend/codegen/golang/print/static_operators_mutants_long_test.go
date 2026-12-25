//go:build sxir_long

package print_test

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// staticFuncEdit applies edit to the lines of each function of the printed parser src whose name
// begins with one of prefixes, and returns the source and the number of functions that edit changed.
// A function runs from its "func " line to the next line "}".
func staticFuncEdit(src string, prefixes []string, edit func(lines []string) []string) (string, int) {
	lines := strings.Split(src, "\n")
	var out []string
	changed := 0
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if !strings.HasPrefix(l, "func ") || !slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(l, "func "+p) }) {
			out = append(out, l)
			continue
		}
		j := i
		for lines[j] != "}" {
			j++
		}
		fn := slices.Clone(lines[i : j+1])
		edited := edit(slices.Clone(fn))
		if !slices.Equal(fn, edited) {
			changed++
		}
		out = append(out, edited...)
		i = j
	}
	return strings.Join(out, "\n"), changed
}

// lineBlocks returns the ranges [start, end] of the lines of the blocks of one level of indentation
// in the body of a function: its unrolled lines.
func lineBlocks(fn []string) [][2]int {
	var blocks [][2]int
	for i, l := range fn {
		if l == "\t{" {
			blocks = append(blocks, [2]int{i, i})
		}
		if l == "\t}" {
			blocks[len(blocks)-1][1] = i
		}
	}
	return blocks
}

// staticLongest names the functions of the longest matches of the Operators Rules printed per rule.
var staticLongest = []string{"longestLedOf", "longestPrefixOf"}

// staticOperatorsFuncs names every function of the Operators Rules printed per rule.
var staticOperatorsFuncs = []string{"longestLedOf", "longestPrefixOf", "operators", "skipTriviaOf"}

// staticCheck is the check of the compute units that the printed functions make, in a parser that
// counts each event; libCheck is that of the library's Operators Rule interpreter, which reads the
// counter in either form of the units.
const (
	staticCheck = "if p.Units > p.UnitsCheck {"
	// blockCheck is the check of the printed functions under block units, which reads the counter
	// with the position.
	blockCheck = "if p.Units+uint64(p.Pos-p.Adj) > p.UnitsCheck {"
	libCheck   = "if p.unitsOver() {"
)

// countedChecks is the patch of the functions printed per rule, and countedLibChecks that of the
// library's Operators Rule interpreter (operators_exec.go), under which each check of the compute units
// that they make counts a unit of its own: the units of a parse then count those checks, which the forms
// must make at the same places.
func countedChecks(src string) string {
	src = strings.ReplaceAll(src, blockCheck, "if p.Units++; p.Units+uint64(p.Pos-p.Adj) > p.UnitsCheck {")
	return strings.ReplaceAll(src, staticCheck, "if p.Units++; p.Units > p.UnitsCheck {")
}

// countedLibChecks is countedChecks as the edit of the library's Operators Rule interpreter: each of its
// checks of the compute units.
var countedLibChecks = mutanttest.Edit{File: "pkg/runtime/libgo/operators_exec.go", Old: libCheck,
	New: "if p.Units++; p.unitsOver() {", Count: 8}

// TestStaticOperatorsMutants is the negative control of the comparisons of the Operators Rules printed
// per rule (go-static-operators) with the engine and with the table interpreter: each mutant of the
// printed functions must make the parsers of staticCases differ, and the unchanged ones must not.
// The order of the unrolled operators shows in the values of operators of two levels that match the
// same text, of which the one declared first wins; a start that leaves out its prefix operators, when
// there are none, in the stale cut failure of an earlier operator; and a right-associative operator
// folded to the left in values. A copy of an operator in place of the table's pointer has no mutant:
// a recorded failure is compared only with the operator of the carried attempt that recorded it, which
// is the same pointer, copy or not. A check of the compute units left out of an unrolled line polls later, which
// no result shows: with every check of the operators counted as a unit, in the library and in the
// printed functions alike, the units of the two forms must agree, and differ with the mutant.
func TestStaticOperatorsMutants(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := staticCases()
	static := common.GenOptions{}
	// A mutant applies to the printed parser of each case, and a case need not hold what it edits (a
	// rule with one operator has nothing to reorder): must counts the functions that each mutant
	// changes over the cases, and changed checks after the run that it changed some.
	var mu sync.Mutex
	edits := map[string]int{}
	must := func(name string, src string, n int) string {
		mu.Lock()
		edits[name] += n
		mu.Unlock()
		return src
	}
	changed := func(name string) {
		mu.Lock()
		defer mu.Unlock()
		if edits[name] == 0 {
			t.Fatalf("%s: the mutant changes no printed function of any case", name)
		}
	}
	mutants := []struct {
		name   string
		edit   string
		mutate func(src string) string
	}{
		{"the operators are unrolled in reverse", "reverse", func(src string) string {
			s, n := staticFuncEdit(src, staticLongest, func(fn []string) []string {
				blocks := lineBlocks(fn)
				if len(blocks) < 2 {
					return fn
				}
				var texts [][]string
				for _, b := range blocks {
					texts = append(texts, slices.Clone(fn[b[0]:b[1]+1]))
				}
				slices.Reverse(texts)
				out := slices.Clone(fn[:blocks[0][0]])
				for k, b := range blocks {
					out = append(out, texts[k]...)
					next := len(fn)
					if k+1 < len(blocks) {
						next = blocks[k+1][0]
					}
					out = append(out, fn[b[1]+1:next]...)
				}
				return out
			})
			return must("reverse", s, n)
		}},
		{"a start without prefix operators leaves them out", "prefix", func(src string) string {
			s, n := staticFuncEdit(src, []string{"longestPrefixOf"}, func(fn []string) []string {
				if len(lineBlocks(fn)) > 0 {
					return fn
				}
				for i, l := range fn {
					if l == "\tp.CutFailed = cutFailed" {
						fn[i] = "\t_ = cutFailed"
					}
				}
				return fn
			})
			return must("prefix", s, n)
		}},
		{"a right-associative operator binds its right operand at its own level", "right", func(src string) string {
			s, n := staticFuncEdit(src, []string{"operatorsExpr"}, func(fn []string) []string {
				for i := range fn[:len(fn)-1] {
					if strings.HasSuffix(fn[i], `if op.Assoc == "right" {`) && strings.HasSuffix(fn[i+1], "rmin--") {
						fn[i+1] = strings.Replace(fn[i+1], "rmin--", "_ = rmin", 1)
					}
				}
				return fn
			})
			return must("right", s, n)
		}},
	}
	for _, m := range mutants {
		mutate := func(src []byte) []byte { return []byte(m.mutate(string(src))) }
		mismatches := codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, static, mutate)
		changed(m.edit)
		if len(mismatches) == 0 {
			t.Errorf("parsers in whose Operators Rule functions %s agree with the engine", m.name)
		}
	}

	// The checks of the compute units, counted.
	lib := codegentest.LibCopyWith(t, func(name, src string) string {
		if name != path.Base(countedLibChecks.File) {
			return src
		}
		out, err := countedLibChecks.Apply(src)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}, nil)
	counted := func(drop bool) func([]byte) []byte {
		return func(src []byte) []byte {
			s := string(src)
			if drop {
				var n int
				s, n = staticFuncEdit(s, []string{"longestLedOf"}, func(fn []string) []string {
					blocks := lineBlocks(fn)
					if len(blocks) == 0 || fn[blocks[0][0]+1] != "\t\t"+staticCheck {
						return fn
					}
					first := blocks[0][0] + 1
					return append(fn[:first:first], fn[first+3:]...)
				})
				must("drop", s, n)
			}
			s, n := staticFuncEdit(s, staticOperatorsFuncs, func(fn []string) []string {
				for i, l := range fn {
					fn[i] = countedChecks(l)
				}
				return fn
			})
			return []byte(must("count", s, n))
		}
	}
	table := codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, tableOperators, nil)
	if len(table) == 0 {
		t.Fatal("counting the checks of the operators changes no units of the table interpreter")
	}
	same := codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, static, counted(false))
	if d := fmt.Sprint(same); d != fmt.Sprint(table) {
		t.Errorf("with the checks of the operators counted, the forms differ:\nstatic %s\ntable  %s", codegentest.Clip(d, 2000), codegentest.Clip(fmt.Sprint(table), 2000))
	}
	changed("count")
	dropped := codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, static, counted(true))
	changed("drop")
	if fmt.Sprint(dropped) == fmt.Sprint(table) {
		t.Error("parsers whose first unrolled operator line makes no check of the compute units count the checks of the table interpreter")
	}

	// The block form of the checks: under block units the printed functions read the counter with the
	// position, and each of their checks counts a unit of its own in that form too.
	block := common.GenOptions{Opt: map[string]int{print.BlockUnits: 1}}
	blockCounted := func(src []byte) []byte {
		s, n := staticFuncEdit(string(src), staticOperatorsFuncs, func(fn []string) []string {
			for i, l := range fn {
				fn[i] = countedChecks(l)
			}
			return fn
		})
		return []byte(must("block-count", s, n))
	}
	blockSame := codegentest.GeneratedParsersUnitsMismatchesWithLib(t, goBin, lib, cases, block, blockCounted)
	if d := fmt.Sprint(blockSame); d != fmt.Sprint(table) {
		t.Errorf("under block units, with the checks of the operators counted, the forms differ:\nblock %s\ntable %s", codegentest.Clip(d, 2000), codegentest.Clip(fmt.Sprint(table), 2000))
	}
	changed("block-count")
}

// withoutMissing is the mutant of the functions printed per rule that are specialized without the
// insertion events: no missing-token activation, no insertions kept in an attempt or replayed, and no
// rewind of the insertions after the trivia.
func withoutMissing(src string) (string, int) {
	return staticFuncEdit(src, staticOperatorsFuncs, func(fn []string) []string {
		var out []string
		for _, l := range fn {
			switch {
			case strings.Contains(l, "p.MissingActivation()"), strings.Contains(l, "p.SetMissingActivation("),
				strings.Contains(l, "p.ResetMissing("):
				continue
			case strings.Contains(l, "p.NewestMissing()"):
				l = strings.Replace(l, "p.NewestMissing()", "0", 1)
			case strings.Contains(l, "p.ReplayMissing(a.Ins, a.Errs, false)"):
				l = strings.Replace(l, "p.ReplayMissing(a.Ins, a.Errs, false)", "p.RecAdd(a.Errs)", 1)
			}
			out = append(out, strings.Replace(l, ", Ins: p.MissingSince(m0.Missing)}", "}", 1))
		}
		return out
	})
}

// TestStaticOperatorsRecognizeOnlyMutant is the negative control of TestStaticOperatorsRecognizeOnly:
// recognize-only parsers whose functions printed per rule are specialized without the insertion
// events must differ from the engine in the missing-token mode.
func TestStaticOperatorsRecognizeOnlyMutant(t *testing.T) {
	t.Parallel()
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	cases := staticInsertionCases(t)
	codegentest.EachMode(t, func(t *testing.T) {
		var mu sync.Mutex
		edited := 0
		mutate := func(code []byte) []byte {
			s, n := withoutMissing(string(code))
			mu.Lock()
			edited += n
			mu.Unlock()
			return []byte(s)
		}
		if len(codegentest.GeneratedRecognizersMismatches(t, goBin, cases, common.GenOptions{}, 8, mutate)) == 0 {
			t.Error("recognize-only parsers without the insertion events in the functions printed per rule agree with the engine")
		}
		if edited == 0 {
			t.Fatal("the mutant changes no printed function")
		}
	})
}

// staticBlockConsumer parses a long infix chain with each parser under a small compute limit and
// prints the units that the limit error reports, as blockCheckConsumer does for a loop of statements.
const staticBlockConsumer = `package main

import (
	"errors"
	"fmt"
	"strings"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"blockcheck/good"
	"blockcheck/bad"
)

func used(err error) uint64 {
	var le *sxirruntime.LimitError
	if !errors.As(err, &le) {
		panic(fmt.Sprintf("no limit error: %v", err))
	}
	return le.Used
}

func main() {
	in := strings.Repeat("1+", LINES) + "1"
	o := sxirruntime.WithLimits(sxirruntime.Limits{Compute: LIMIT})
	_, err := good.Parse(in, o)
	fmt.Println(used(err))
	_, err = bad.Parse(in, o)
	fmt.Println(used(err))
}
`

// TestStaticOperatorsBlockCheckBound is the negative control of the block form of the checks in the
// Operators Rules printed per rule (go-static-operators) under block units. The chain of operators
// is one long rule of the printed functions, and the check of the counter there reads the position
// with the base: a check that reads only the base polls behind the position by the input it passed,
// so it stops the parse far past the limit. The bound is that of TestBlockUnitsCheckBound.
func TestStaticOperatorsBlockCheckBound(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	// The operand is one character, so that no loop outside the Operators functions prints a check of
	// the counter: the checks of the chain are then the only ones the mutant can reach.
	g, err := parseTest("rule main = e $$\nrule e = #operators {\n    operand [0-9]\n    level { infix left \"+\" / \"-\" }\n}")
	if err != nil {
		t.Fatal(err)
	}
	const (
		lines = 20000 // each "1+" is one operator and two units
		limit = 1000
		bound = limit + 4096 + 64
	)
	dir := t.TempDir()
	opts := common.GenOptions{Start: "main", Opt: map[string]int{print.BlockUnits: 1}}
	parser := codegentest.GeneratePackageIn(t, dir, "blockcheck", "good", g, opts)
	// inOperators counts the lines of the Operators Rule functions that hold the block form of the check.
	inOperators := func(src string) int {
		n := 0
		staticFuncEdit(src, staticOperatorsFuncs, func(fn []string) []string {
			for _, l := range fn {
				if strings.Contains(l, blockCheck) {
					n++
				}
			}
			return fn
		})
		return n
	}
	if inOperators(parser) == 0 {
		t.Fatalf("the Operators Rule functions print no check %q", blockCheck)
	}
	codegentest.GeneratePackageIn(t, dir, "blockcheck", "bad", g, opts)
	src, err := os.ReadFile(filepath.Join(dir, "bad", "parser.go"))
	if err != nil {
		t.Fatal(err)
	}
	// The mutant reads only the base in the Operators Rule functions, and must change one of them.
	bad, n := staticFuncEdit(string(src), staticOperatorsFuncs, func(fn []string) []string {
		for i, l := range fn {
			fn[i] = strings.ReplaceAll(l, blockCheck, "if p.Units > p.UnitsCheck {")
		}
		return fn
	})
	if n == 0 || inOperators(bad) != 0 {
		t.Fatalf("the mutant changes no check of the Operators Rule functions (changed %d)", n)
	}
	main := strings.NewReplacer("LINES", strconv.Itoa(lines), "LIMIT", strconv.Itoa(limit)).Replace(staticBlockConsumer)
	for name, content := range map[string]string{
		"go.mod":        codegentest.GoModAt("blockcheck", codegentest.LibCopy()),
		"main.go":       main,
		"bad/parser.go": bad,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	f := strings.Fields(string(out))
	if len(f) != 2 {
		t.Fatalf("output %q", out)
	}
	good, _ := strconv.ParseUint(f[0], 10, 64)
	broken, _ := strconv.ParseUint(f[1], 10, 64)
	if good <= limit || good > bound {
		t.Errorf("the parse stopped at %d units, want past the limit %d and within %d", good, limit, bound)
	}
	if broken <= bound {
		t.Errorf("the mutant whose block-form check reads only the base stopped at %d units, within the bound %d: the test does not see the check", broken, bound)
	}
}
