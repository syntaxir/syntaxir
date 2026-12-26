package codegentest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// SuffixWalkGrammar is the grammar of the suffix walk (#397): at each position x walks the rest of the
// run with s+, fails at the missing "!", then takes one s. The walk at position i reuses the records of
// the walks after it, and its list has n-i elements that a failed branch never reads.
const SuffixWalkGrammar = "rule main = x* $$\nrule x = a / s\nrule a = t:s+ \"!\" => len($t)\nrule s = \"s\" => 1"

// SuffixWalkSizes are the n of the suffix walk: the input is n copies of "s", with no "!".
var SuffixWalkSizes = []int{50, 100, 200, 400}

// FailedBranchGrammar is a walk that exists only inside a failed branch: the first branch walks the
// whole run s+ and fails at "!"; the second branch takes the run by its span and never reads its list.
// A parse of the input s^n "x" therefore materializes no children at all.
const FailedBranchGrammar = "rule main = (a / b) $$\nrule a = t:s+ \"!\" => len($t)\nrule b = u:s* \"x\" => len($u)\nrule s = \"s\" => 1"

// FailedBranchSizes are the n of the failed-branch case.
var FailedBranchSizes = []int{50, 100, 200, 400}

// suffixWalkTest counts the children that lazy list nodes materialize (the test hook
// X_kidsMaterialized) and requires the count to be linear in n: the result reads the n elements at
// most once, and a failed walk materializes nothing.
const suffixWalkTest = `package suffixwalk

import (
	"fmt"
	"strings"
	"testing"

	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
)

func TestSuffixWalkMaterializesLinearly(t *testing.T) {
	var count int
	sxirrt.X_kidsMaterialized = func(n int) { count += n }
	defer func() { sxirrt.X_kidsMaterialized = nil }()
	for _, n := range []int{SIZES} {
		count = 0
		d, err := NewDocument(strings.Repeat("s", n))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.ParseValue(); err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		if d.Stats().Reused == 0 {
			t.Fatalf("n=%d: the parse reused no record, so the walks share nothing", n)
		}
		if count > 2*n {
			t.Fatalf("n=%d: %d children materialized, not linear in n (not linear)", n, count)
		}
		fmt.Printf("suffix walk n=%d materialized=%d reused=%d\n", n, count, d.Stats().Reused)
	}
}
`

// failedBranchTest requires a parse whose walk lies in a failed branch to materialize no child.
const failedBranchTest = `package failedbranch

import (
	"fmt"
	"strings"
	"testing"

	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
)

func TestFailedBranchMaterializesNothing(t *testing.T) {
	var count int
	sxirrt.X_kidsMaterialized = func(n int) { count += n }
	defer func() { sxirrt.X_kidsMaterialized = nil }()
	for _, n := range []int{SIZES} {
		count = 0
		d, err := NewDocument(strings.Repeat("s", n) + "x")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.ParseValue(); err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		if count != 0 {
			t.Fatalf("n=%d: %d children materialized by the failed walk (must be 0)", n, count)
		}
		fmt.Printf("failed branch n=%d materialized=%d\n", n, count)
	}
}
`

// libraryCheck generates grammar with the library (PatchedLib: changed as GoLibPatchEnv says), runs the
// test source test (with the sizes substituted for SIZES) in a module named pkg, and reports whether
// the test passed and the output of go test. It does not fail t, so a test can check that a broken
// library fails.
func libraryCheck(t *testing.T, pkg, grammar, test string, sizes []int, o common.GenOptions) (passed bool, out string) {
	t.Helper()
	NeedsBudgetControls(t)
	dir := t.TempDir()
	write := func(name string, content []byte) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", []byte(GoModAt(pkg, PatchedLib(t))))
	g, err := compiletest.Parse(grammar)
	if err != nil {
		t.Fatal(err)
	}
	o.Package, o.Start = pkg, "main"
	code, err := GenerateCode(t, g, o)
	if err != nil {
		t.Fatal(err)
	}
	write("parser.go", code)
	names := make([]string, len(sizes))
	for i, n := range sizes {
		names[i] = strconv.Itoa(n)
	}
	write("parser_test.go", []byte(strings.ReplaceAll(test, "SIZES", strings.Join(names, ", "))))
	cmd := childexec.Command("go", "test", "-count=1", "-v", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", GoFlagsEnv)
	out2, err := cmd.CombinedOutput()
	return err == nil, string(out2)
}

// SuffixWalkLinear checks the suffix walk on the library (see libraryCheck).
func SuffixWalkLinear(t *testing.T) (passed bool, out string) {
	t.Helper()
	return libraryCheck(t, "suffixwalk", SuffixWalkGrammar, suffixWalkTest, SuffixWalkSizes, common.GenOptions{Types: true, Document: true})
}

// FailedBranchCheck checks the failed-branch case on the library (see libraryCheck).
func FailedBranchCheck(t *testing.T) (passed bool, out string) {
	t.Helper()
	return libraryCheck(t, "failedbranch", FailedBranchGrammar, failedBranchTest, FailedBranchSizes, common.GenOptions{Types: true, Document: true})
}

// MaterializeAtWalkEndSpec is the edit that makes the library's list node materialize its children at
// once when its walk ends. Every failed walk then copies its whole suffix: the broken copy of the keyed
// run, quadratic on the suffix walk and nonzero on the failed branch. Applied through GoLibPatchEnv.
func MaterializeAtWalkEndSpec() string {
	b, err := json.Marshal(mutanttest.Edit{
		File: "pkg/runtime/libgo/skip_runs_lib.go",
		Old:  "\t\tn.setLazy(&lazyKids{list: w.vals.tlist})\n",
		New:  "\t\tn.setLazy(&lazyKids{list: w.vals.tlist})\n\t\t_ = n.TKids()\n",
	})
	if err != nil {
		panic(err)
	}
	return string(b)
}

// GeneratedCheck generates grammar with the options o against the library (PatchedLib), runs test (with
// the sizes substituted for SIZES) and reports whether it passed and the output of go test. It is the
// check of a library's behaviour on the parse results (the list contents of a regression test).
func GeneratedCheck(t *testing.T, grammar, test string, sizes []int, o common.GenOptions) (passed bool, out string) {
	t.Helper()
	return libraryCheck(t, "generatedcheck", grammar, test, sizes, o)
}

// ListContentsGrammar is the walk of an unplaced list (#397, B1): item takes the length of the rest of
// the run through a lookahead, so each item's list is the walk of an unplaced suffix.
const ListContentsGrammar = "rule main = item* $$\nrule item = &(t:tail) e => len($t)\nrule tail = e*\nrule e = c:\"a\""

// TypedListCopyGrammar is the typed copy of a lazy list node (#397, B2): each item returns a pair whose two
// fields hold the same walk, one of them converted.
const TypedListCopyGrammar = "type L = node[_]\ntype P = { B L; A node[_] }\nrule main = xs:item* $$\nrule item = &(v:look) e => $v\nrule look = t:tail => P{B: L{$t.(node[_])}, A: $t.(node[_])}\nrule tail = e*\nrule e = c:\"a\""

// ListContentsTest checks that the items of ListContentsGrammar carry the lengths of their rests: n, n-1, ..., 1.
const ListContentsTest = `package generatedcheck

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestListContents(t *testing.T) {
	for _, n := range []int{SIZES} {
		root, err := Parse(strings.Repeat("a", n))
		if err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		got, _ := json.Marshal(root.Value())
		want := make([]int, n)
		for i := range want {
			want[i] = n - i
		}
		wb, _ := json.Marshal(want)
		if string(got) != string(wb) {
			t.Fatalf("n=%d: got %s, want %s", n, got, wb)
		}
	}
}
`

// TypedListCopyTest checks that no list of a TypedListCopyGrammar result is empty: each item's two lists
// hold the rest of the run, so none of them is [] while the run has elements.
const TypedListCopyTest = `package generatedcheck

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTypedListCopy(t *testing.T) {
	for _, n := range []int{SIZES} {
		v, err := ParseValue(strings.Repeat("a", n))
		if err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		got, _ := json.Marshal(v)
		if c := strings.Count(string(got), "[]"); c != 0 {
			t.Fatalf("n=%d: %d empty lists in %.200s", n, c, got)
		}
	}
}
`

// LenGrammar takes the length of each walk of the keyed run (#397, H1): len of a node is 0 units and
// materializes nothing, so the walks of the run stay unmaterialized in the parse.
const LenGrammar = "rule main = item* $$\nrule item = &(t:tail) e => len($t)\nrule tail = e*\nrule e = c:\"a\""

// lenTest requires the parse of LenGrammar to materialize no child at all.
const lenTest = `package lenpath

import (
	"fmt"
	"strings"
	"testing"

	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
)

func TestLenMaterializesNothing(t *testing.T) {
	var count int
	sxirrt.X_kidsMaterialized = func(n int) { count += n }
	defer func() { sxirrt.X_kidsMaterialized = nil }()
	for _, n := range []int{SIZES} {
		count = 0
		d, err := NewDocument(strings.Repeat("a", n))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.ParseValue(); err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		if count != 0 {
			t.Fatalf("n=%d: %d children materialized by len (must be 0)", n, count)
		}
		fmt.Printf("len n=%d materialized=%d\n", n, count)
	}
}
`

// LenCheck checks that len of each walk of the keyed run materializes nothing (see lenTest).
func LenCheck(t *testing.T) (passed bool, out string) {
	t.Helper()
	return libraryCheck(t, "lenpath", LenGrammar, lenTest, []int{50, 100, 200, 400}, common.GenOptions{Types: true, Document: true})
}
