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

// SuffixWalkGrammar is the grammar of the suffix walk: at each position x walks the rest of the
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

// SuffixWalkLinear checks the suffix walk on the library (see libraryCheck).
func SuffixWalkLinear(t *testing.T) (passed bool, out string) {
	t.Helper()
	return libraryCheck(t, "suffixwalk", SuffixWalkGrammar, suffixWalkTest, SuffixWalkSizes, common.GenOptions{Types: true, Document: true})
}

// suffixWalkPlainTest is suffixWalkTest for the parser without a Document: the typed plain parse (ParseValue)
// places the walks' lists, which the Document parse of the suffix walk never does, so the test counts the
// placements too (X_placedHook) and requires each parse to place at least one list.
const suffixWalkPlainTest = `package suffixwalk

import (
	"fmt"
	"strings"
	"testing"

	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
)

func TestSuffixWalkPlainMaterializesLinearly(t *testing.T) {
	var count, placed int
	sxirrt.X_kidsMaterialized = func(n int) { count += n }
	sxirrt.X_placedHook = func() { placed++ }
	defer func() { sxirrt.X_kidsMaterialized = nil; sxirrt.X_placedHook = nil }()
	for _, n := range []int{SIZES} {
		count, placed = 0, 0
		if _, err := ParseValue(strings.Repeat("s", n)); err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		if placed == 0 {
			t.Fatalf("n=%d: the parse placed no list, so the placed branch did not run", n)
		}
		if count > 2*n {
			t.Fatalf("n=%d: the parse materialized %d children, more than 2n", n, count)
		}
		fmt.Printf("suffix walk plain n=%d placed=%d materialized=%d\n", n, placed, count)
	}
}
`

// SuffixWalkPlainSizes are the n of the plain suffix walk. A run site turns hot only when a walk spans
// runHotSpan (64) characters, and only a hot site places its lists (the placed branch), so the sizes start
// above that span; at n = 50 the plain parse never places a list.
var SuffixWalkPlainSizes = []int{100, 200, 400}

// SuffixWalkPlainLinear checks the suffix walk on the typed plain parser (no Document; see libraryCheck).
func SuffixWalkPlainLinear(t *testing.T) (passed bool, out string) {
	t.Helper()
	return libraryCheck(t, "suffixwalk", SuffixWalkGrammar, suffixWalkPlainTest, SuffixWalkPlainSizes, common.GenOptions{Types: true})
}

// failedBranchPlainTest is failedBranchTest for the typed plain parser (ParseValue, no Document). No walk of this
// grammar begins below an earlier one, so its site never turns hot and no list is placed: the test checks that a
// walk without a placed list materializes nothing, and FailedValuesCheck checks the walks that place one.
const failedBranchPlainTest = `package failedbranch

import (
	"fmt"
	"strings"
	"testing"

	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
)

func TestFailedBranchPlainMaterializesNothing(t *testing.T) {
	var count int
	sxirrt.X_kidsMaterialized = func(n int) { count += n }
	defer func() { sxirrt.X_kidsMaterialized = nil }()
	for _, n := range []int{SIZES} {
		count = 0
		if _, err := ParseValue(strings.Repeat("s", n) + "x"); err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		if count != 0 {
			t.Fatalf("n=%d: %d children materialized by the failed walk (must be 0)", n, count)
		}
		fmt.Printf("failed branch plain n=%d materialized=%d\n", n, count)
	}
}
`

// FailedBranchPlainSizes are the n of the plain failed-branch case, above the hot span (see SuffixWalkPlainSizes).
var FailedBranchPlainSizes = []int{100, 200, 400}

// FailedBranchPlainCheck checks the failed-branch case on the typed plain parser (see libraryCheck).
func FailedBranchPlainCheck(t *testing.T) (passed bool, out string) {
	t.Helper()
	return libraryCheck(t, "failedbranch", FailedBranchGrammar, failedBranchPlainTest, FailedBranchPlainSizes, common.GenOptions{Types: true})
}

// FailedValuesGrammar is a repetition whose list is placed (main is x*), where the first two alternatives
// walk the run s+ and fail at their trailing literal ("!" and "?"). The walk of the second is hot and records
// its visits, and the third alternative matches one s. The values of the failed alternatives are never read,
// so a parse of s^n must materialize none of them.
const FailedValuesGrammar = "rule main = x* $$\nrule x = a / b / s\nrule a = t:s+ \"!\" => len($t)\nrule b = u:s+ \"?\" => len($u)\nrule s = \"s\" => 1"

// failedValuesTest checks, on the typed plain parser, that the failed alternatives place their lists (the
// placed branch ran: X_placedHook counts it) and that the parse materializes none of their children.
const failedValuesTest = `package failedvalues

import (
	"fmt"
	"strings"
	"testing"

	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
)

func TestFailedValuesMaterializeNothing(t *testing.T) {
	var count, placed, recorded int
	sxirrt.X_kidsMaterialized = func(n int) { count += n }
	sxirrt.X_placedHook = func() { placed++ }
	sxirrt.X_recordedHook = func(n int) { recorded += n }
	defer func() { sxirrt.X_kidsMaterialized = nil; sxirrt.X_placedHook = nil; sxirrt.X_recordedHook = nil }()
	for _, n := range []int{SIZES} {
		count, placed, recorded = 0, 0, 0
		if _, err := ParseValue(strings.Repeat("s", n)); err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		if placed == 0 {
			t.Fatalf("n=%d: the parse placed no list, so the placed branch did not run", n)
		}
		if recorded == 0 {
			t.Fatalf("n=%d: the walks that reused no record recorded no values (the failed alternatives built none)", n)
		}
		if count != 0 {
			t.Fatalf("n=%d: %d children materialized by the failed alternatives (must be 0)", n, count)
		}
		fmt.Printf("failed values n=%d placed=%d recorded=%d materialized=%d\n", n, placed, recorded, count)
	}
}
`

// FailedValuesSizes are the n of the failed-values case, above the hot span (see SuffixWalkPlainSizes).
var FailedValuesSizes = []int{100, 200, 400}

// FailedValuesCheck checks the failed-values case on the typed plain parser (see libraryCheck).
func FailedValuesCheck(t *testing.T) (passed bool, out string) {
	t.Helper()
	return libraryCheck(t, "failedvalues", FailedValuesGrammar, failedValuesTest, FailedValuesSizes, common.GenOptions{Types: true})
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
		Old:  "\t\tn = p.newRun(TSeq{Span: tspan(p.position(start), p.position(p.Pos)), Typ: valueimpl.TypeList, fresh: true}, w.vals.tlist)\n",
		New:  "\t\tn = p.newRun(TSeq{Span: tspan(p.position(start), p.position(p.Pos)), Typ: valueimpl.TypeList, fresh: true}, w.vals.tlist)\n\t\t_ = n.TKids()\n",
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

// ListContentsGrammar takes the length of the rest of the run through a lookahead at each item, so the values of
// the items are the lengths of the lists that the walks of tail return. On a run shorter than the hot span the walks
// place no list; on a longer one they place lists and take each other's records.
const ListContentsGrammar = "rule main = item* $$\nrule item = &(t:tail) e => len($t)\nrule tail = e*\nrule e = c:\"a\""

// TypedListCopyGrammar is the typed copy of a lazy list node: each item returns a pair whose two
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

// LenGrammar takes the length of each walk of the keyed run: len of a node is 0 units and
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

// lenPlainTest is lenTest for the typed plain parser (ParseValue, no Document), where the walks' lists are placed. It
// requires a placement at each size, so the check cannot pass by the walks not running (the placed branch runs above
// the hot span, see SuffixWalkPlainSizes).
const lenPlainTest = `package lenpath

import (
	"fmt"
	"strings"
	"testing"

	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
)

func TestLenPlainMaterializesNothing(t *testing.T) {
	var count, placed int
	sxirrt.X_kidsMaterialized = func(n int) { count += n }
	sxirrt.X_placedHook = func() { placed++ }
	defer func() { sxirrt.X_kidsMaterialized = nil; sxirrt.X_placedHook = nil }()
	for _, n := range []int{SIZES} {
		count, placed = 0, 0
		if _, err := ParseValue(strings.Repeat("a", n)); err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		if placed == 0 {
			t.Fatalf("n=%d: the parse placed no list, so the walks of len were not placed", n)
		}
		if count != 0 {
			t.Fatalf("n=%d: %d children materialized by len (must be 0)", n, count)
		}
		fmt.Printf("len n=%d placed=%d materialized=%d\n", n, placed, count)
	}
}
`

// LenPlainSizes are the n of the len check: above the hot span, so the walks are placed (see SuffixWalkPlainSizes).
var LenPlainSizes = []int{100, 200, 400}

// LenPlainCheck checks that len of each walk of the keyed run materializes nothing (see lenPlainTest).
func LenPlainCheck(t *testing.T) (passed bool, out string) {
	t.Helper()
	return libraryCheck(t, "lenpath", LenGrammar, lenPlainTest, LenPlainSizes, common.GenOptions{Types: true})
}

// KeptWalkGrammar keeps the list of every walk that takes a record: item i is the list of the elements from i on.
const KeptWalkGrammar = "rule main = item* $$\nrule item = &(t:tail) e => $t\nrule tail = e*\nrule e = c:\"a\""

// FailedGroupsGrammar walks the rest of the input at each position of a^n, fails at the missing "!" and takes one a:
// the walks at the later positions take the records of the earlier ones, and their lists, whose elements are the
// sequences of a group, are dropped with the branch.
const FailedGroupsGrammar = "rule main = r* $$\nrule r = (\"a\" \"b\"?)* \"!\" / \"a\""

// walkBytesTest measures the bytes that a parse of its grammar allocates and requires them to at most triple
// when n doubles: linear growth doubles them, and walks that copied their suffixes would make it approach 4.
const walkBytesTest = `package generatedcheck

import (
	"runtime"
	"strings"
	"testing"
)

func TestWalkBytes(t *testing.T) {
	var last uint64
	for _, n := range []int{SIZES} {
		input := strings.Repeat("a", n)
		var m0, m1 runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m0)
		_, err := PARSE(input, WithLimits(Limits{Compute: Unlimited, Memory: Unlimited}))
		runtime.ReadMemStats(&m1)
		if err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		got := m1.TotalAlloc - m0.TotalAlloc
		if last > 0 && got > 3*last {
			t.Fatalf("n=%d: %d bytes, not linear in n (half of n takes %d)", n, got, last)
		}
		last = got
	}
}
`

// WalkBytesSizes are the n of WalkBytesCheck: large enough that copied suffixes outweigh the rest of the parse.
var WalkBytesSizes = []int{1000, 2000, 4000}

// WalkBytesCheck reports whether the bytes that a generated parser (typed with ParseValue, or untyped with Parse)
// allocates for the walks of grammar, on a^n, that take each other's records grow linearly in the input. It counts
// no units, so a library whose walks copy their suffixes and charge nothing fails it.
func WalkBytesCheck(t *testing.T, grammar string, typed bool) (passed bool, out string) {
	t.Helper()
	parse := "Parse"
	if typed {
		parse = "ParseValue"
	}
	return GeneratedCheck(t, grammar, strings.ReplaceAll(walkBytesTest, "PARSE", parse), WalkBytesSizes, common.GenOptions{Types: typed})
}

// CopyWalkSuffixSpec is the edit that makes a walk of the library copy the suffix of the record it takes, of typed
// values or of nodes, and count neither units nor memory for the copy. Applied through GoLibPatchEnv.
func CopyWalkSuffixSpec(typed bool) string {
	e := mutanttest.Edit{
		File: "pkg/runtime/libgo/skip_runs_lib.go",
		Old:  "tail, cut := rn.list.SuffixCounted(rn.at, p.shift)",
		New:  "tail, _ := valueimpl.NewChunkedCounted(rn.list.AppendTo(nil, p.shift)[rn.at:])\n\t\tvar cut valueimpl.Made",
	}
	if typed {
		e = mutanttest.Edit{
			File: "pkg/runtime/libgo/skip_runs_lib.go",
			Old:  "tail, cut := rn.list.SuffixCounted(rn.at, typedShift)",
			New:  "tail, _ := valueimpl.NewChunkedCounted(rn.list.AppendTo(nil, typedShift)[rn.at:])\n\t\t\tvar cut valueimpl.Made",
		}
	}
	return LibEditSpec(e)
}
