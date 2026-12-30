//go:build sxir_long

package print_test

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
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

// staticCheck is the check of the compute units that the library and the printed functions make.
const staticCheck = "if p.Units > p.UnitsCheck {"

// countedChecks is the patch of the library's Operators Rule interpreter (operators_exec.go) and of the
// functions printed per rule under which each check of the compute units that they make counts a unit
// of its own: the units of a parse then count those checks, which the forms must make at the same
// places.
func countedChecks(src string) string {
	return strings.ReplaceAll(src, staticCheck, countedLibChecks.New)
}

// countedLibChecks is countedChecks as the edit of the library's Operators Rule interpreter: each of its
// checks of the compute units.
var countedLibChecks = mutanttest.Edit{File: "pkg/runtime/libgo/operators_exec.go", Old: staticCheck,
	New: "if p.Units++; p.Units > p.UnitsCheck {", Count: 12}

// TestStaticOperatorsMutants is the negative control of the comparisons of the Operators Rules printed
// per rule (go-static-operators) with the engine and with the table interpreter: each mutant of the
// printed functions must make the parsers of staticCases differ, and the unchanged ones must not. The
// order of the unrolled operators shows in the values of operators of two levels that match the same
// text, of which the one declared first wins; a start that leaves out its prefix operators, when there
// are none, in the stale cut failure of an earlier operator; and a right-associative operator folded
// to the left in values. The lines of a list without operators restore the cut failure only without
// operator-line-state, so the mutant of that start runs on the parsers without the settings of the
// node parser, and every other one on the parsers of the default settings. A copy of an operator in
// place of the table's pointer has no mutant: a recorded failure is compared only with the operator of
// the carried attempt that recorded it, which is the same pointer, copy or not. A check of the compute
// units left out of an unrolled line polls later, which no result shows: with every check of the
// operators counted as a unit, in the library and in the printed functions alike, the units of the two
// forms must agree, and differ with the mutant.
func TestStaticOperatorsMutants(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	goBin := "go"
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
		opts   common.GenOptions
		mutate func(src string) string
	}{
		{"the operators are unrolled in reverse", "reverse", static, func(src string) string {
			s, n := staticFuncEdit(src, staticLongest, func(fn []string) []string {
				blocks := lineBlocks(fn)
				if len(blocks) < 2 {
					return fn
				}
				// The read of the dispatch row stays before every block that tests it: the mutant
				// changes the order of the operators and no row.
				out := slices.Clone(fn[:blocks[0][0]])
				var texts [][]string
				for _, b := range blocks {
					var text []string
					for _, l := range fn[b[0] : b[1]+1] {
						if strings.HasPrefix(l, "\t\trow = ") {
							out = append(out, l)
							continue
						}
						text = append(text, l)
					}
					texts = append(texts, text)
				}
				slices.Reverse(texts)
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
		{"a start without prefix operators leaves them out", "prefix", withoutNodeSettings, func(src string) string {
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
		{"a right-associative operator binds its right operand at its own level", "right", static, func(src string) string {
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
		mismatches := codegentest.GeneratedParsersUnitsMismatches(t, goBin, cases, m.opts, mutate)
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
	goBin := "go"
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
