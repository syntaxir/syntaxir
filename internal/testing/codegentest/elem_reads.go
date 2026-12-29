package codegentest

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// ElemReadPath is an action expression that reads the elements of $t, the walk of the rest of a keyed run.
type ElemReadPath struct {
	// Name names the path in test output.
	Name string
	// Expr is the action of the item that reads $t.
	Expr string
	// Builds reports that the expression builds a list of the elements it reads (map, concat), which
	// takes memory in proportion to them; the allocation check leaves such a path out.
	Builds bool
	// Value is the value of the item at position i of a run of n elements, or "" when the check does
	// not compare it.
	Value func(i, n int) string
}

// ElemReadPaths are the element-reading paths of action expressions: indexing, the iterating built-in
// functions, concat, a cast to a list type, which checks every element, and a conversion. The first,
// len, reads no element and is the baseline of the allocation checks.
var ElemReadPaths = []ElemReadPath{
	{Name: "len", Expr: "len($t)", Value: func(i, n int) string { return strconv.Itoa(n - i) }},
	{Name: "index", Expr: "$t[0]"},
	{Name: "last index", Expr: "$t[len($t) - 1]"},
	{Name: "foldl", Expr: "foldl(true, $t, (a, x) => a)", Value: func(i, n int) string { return "true" }},
	{Name: "foldr", Expr: "foldr(true, $t, (a, x) => a)", Value: func(i, n int) string { return "true" }},
	{Name: "filter", Expr: "len(filter($t, (x) => false))", Value: func(i, n int) string { return "0" }},
	{Name: "map", Expr: "len(map($t, (x) => x))", Builds: true, Value: func(i, n int) string { return strconv.Itoa(n - i) }},
	{Name: "concat", Expr: "len(concat($t))", Builds: true, Value: func(i, n int) string { return strconv.Itoa(n - i) }},
	{Name: "cast", Expr: "$t.(node[[]_]) == nil", Value: func(i, n int) string { return "false" }},
	{Name: "cast index", Expr: "$t.(node[[]_])[0]"},
	{Name: "conversion", Expr: "L{$t} == nil", Value: func(i, n int) string { return "false" }},
}

// ElemReadGrammar is the grammar of the element reads: the input "k:" followed by n copies of "a" takes
// alternative k of main, whose items each read the walk of the rest of the run with ElemReadPaths[k].
// Every walk of the run is the suffix of the one before it, so a read that copied the elements of its
// walk would copy n-i elements at item i, quadratic in n in all.
func ElemReadGrammar() string {
	var b strings.Builder
	b.WriteString("type L = node[_]\n@start\nrule main = ")
	for k := range ElemReadPaths {
		if k > 0 {
			b.WriteString(" / ")
		}
		fmt.Fprintf(&b, "(%q xs:item%d* $$ => $xs)", strconv.Itoa(k)+":", k)
	}
	b.WriteString("\n")
	for k, p := range ElemReadPaths {
		fmt.Fprintf(&b, "rule item%d = &(t:tail) e => %s\n", k, p.Expr)
	}
	b.WriteString("rule tail = e*\nrule e = c:\"a\"\n")
	return b.String()
}

// ElemReadInput is the input of path k of size n.
func ElemReadInput(k, n int) string { return strconv.Itoa(k) + ":" + strings.Repeat("a", n) }

// ElemReadSizes are the n of the element reads.
var ElemReadSizes = []int{500, 2000}

// ElemReadSlack is the most bytes per element of the run that a path may allocate above len in the
// allocation checks. A read in place allocates a few dozen bytes per item; one that copies the walk
// allocates 8 bytes per element of it, over 2000 bytes per item at the smallest size and 8000 at the
// largest.
const ElemReadSlack = 512

// elemReadNames returns the Go literals of the path names, for a test source.
func elemReadNames() string {
	var q []string
	for _, p := range ElemReadPaths {
		q = append(q, strconv.Quote(p.Name))
	}
	return strings.Join(q, ", ")
}

// elemReadsTypedTest counts the children that lazy list nodes materialize (X_kidsMaterialized) in the
// Document parse of every path, which must be none: no path reads the elements of a walk by
// materializing it. Each parse must reuse records, so that its walks are shared runs. The parses have no
// compute limit: map and concat build a list of each walk, quadratic in n in all, as their results are.
const elemReadsTypedTest = `package elemreads

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
)

func TestElemReadsMaterializeNothing(t *testing.T) {
	var count int
	sxirrt.X_kidsMaterialized = func(n int) { count += n }
	defer func() { sxirrt.X_kidsMaterialized = nil }()
	for k, name := range []string{NAMES} {
		for _, n := range []int{SIZES} {
			count = 0
			d, err := NewDocument(strconv.Itoa(k) + ":" + strings.Repeat("a", n))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.ParseValue(WithLimits(Limits{Compute: Unlimited})); err != nil {
				t.Fatalf("%s n=%d: %v", name, n, err)
			}
			if d.Stats().Reused == 0 {
				t.Fatalf("%s n=%d: the parse reused no record, so its walks share nothing", name, n)
			}
			if count != 0 {
				t.Errorf("path %s n=%d: %d children materialized (must be 0)", name, n, count)
			}
			fmt.Printf("elem reads %s n=%d materialized=%d\n", name, n, count)
		}
	}
}
`

// elemReadsUntypedTest measures the bytes that the parse of every path allocates, and requires each
// path that builds no list to allocate at most ElemReadSlack bytes per element above len: a read in
// place allocates nothing per element it reads. It also compares the values of the paths that have one.
// The parses have no compute limit, as in the typed test.
const elemReadsUntypedTest = `package elemreads

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestElemReadsAllocateInPlace(t *testing.T) {
	names := []string{NAMES}
	builds := []bool{BUILDS}
	want := map[string]string{WANT}
	for _, n := range []int{SIZES} {
		var base uint64
		for k, name := range names {
			input := strconv.Itoa(k) + ":" + strings.Repeat("a", n)
			var m0, m1 runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&m0)
			root, err := Parse(input, WithLimits(Limits{Compute: Unlimited}))
			runtime.ReadMemStats(&m1)
			if err != nil {
				t.Fatalf("%s n=%d: %v", name, n, err)
			}
			got := m1.TotalAlloc - m0.TotalAlloc
			if k == 0 {
				base = got
			} else if !builds[k] && got > base+SLACK*uint64(n) {
				t.Errorf("path %s n=%d: %d bytes, %d per element above len %d (most %d): the read copies the walk", name, n, got, int64(got-base)/int64(n), base, SLACK)
			}
			if w, ok := want[fmt.Sprintf("%s/%d", name, n)]; ok {
				var vals []any
				for _, x := range root.Elems() {
					vals = append(vals, x.Value())
				}
				if b, _ := json.Marshal(vals); string(b) != w {
					t.Errorf("path %s n=%d: value %.120s, want %.120s", name, n, b, w)
				}
			}
			fmt.Printf("elem reads %s n=%d bytes=%d\n", name, n, got)
		}
	}
}
`

// elemReadsSource fills the placeholders of a test source of the element reads.
func elemReadsSource(src string, sizes []int) string {
	var builds, want []string
	for _, p := range ElemReadPaths {
		builds = append(builds, strconv.FormatBool(p.Builds))
		if p.Value == nil {
			continue
		}
		for _, n := range sizes {
			vals := make([]json.RawMessage, n)
			for i := range vals {
				vals[i] = json.RawMessage(p.Value(i, n))
			}
			b, err := json.Marshal(vals)
			if err != nil {
				panic(err)
			}
			want = append(want, fmt.Sprintf("%q: %q", fmt.Sprintf("%s/%d", p.Name, n), b))
		}
	}
	r := strings.NewReplacer("NAMES", elemReadNames(), "BUILDS", strings.Join(builds, ", "), "WANT", strings.Join(want, ", "), "SLACK", strconv.Itoa(ElemReadSlack))
	return r.Replace(src)
}

// ElemReadsTypedCheck runs the element reads on the typed Document parser of the library (PatchedLib;
// see libraryCheck) and reports whether every path materialized nothing.
func ElemReadsTypedCheck(t *testing.T) (passed bool, out string) {
	t.Helper()
	return libraryCheck(t, "elemreads", ElemReadGrammar(), elemReadsSource(elemReadsTypedTest, ElemReadSizes), ElemReadSizes, common.GenOptions{Types: true, Document: true})
}

// ElemReadsUntypedCheck runs the element reads on the untyped parser of the library (PatchedLib) and
// reports whether every path that builds no list read its walk in place.
func ElemReadsUntypedCheck(t *testing.T) (passed bool, out string) {
	t.Helper()
	return libraryCheck(t, "elemreads", ElemReadGrammar(), elemReadsSource(elemReadsUntypedTest, ElemReadSizes), ElemReadSizes, common.GenOptions{})
}

// LibEditSpec returns the GoLibPatchEnv value of the edit e.
func LibEditSpec(e mutanttest.Edit) string {
	b, err := json.Marshal(e)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// CopyItemsSpec is the edit that makes the untyped library take every list as one that it can have without a
// copy (valFlat), by copying the elements of a list at a distance or in chunks into a new slice, as a read
// that materializes its walk does. Applied through GoLibPatchEnv.
func CopyItemsSpec() string {
	return LibEditSpec(mutanttest.Edit{
		File: "pkg/runtime/libgo/action_value.go",
		Old:  ValFlatText,
		New:  ValFlatCopies,
	})
}

// ValFlatText is the text of valFlat, in the library and in the engine, that takes the elements of a list only if
// it need not copy them, and ValFlatCopies the text that copies them.
const (
	ValFlatText   = "\tif t, d := valueimpl.Follow(n, 0); d == 0 && D(t).Chunked() == nil {\n\t\treturn D(t).MaterializeElems(nil), true\n\t}\n\treturn nil, false\n"
	ValFlatCopies = "\tt, d := valueimpl.Follow(n, 0)\n\treturn D(t).MaterializeElemsAt(d, valueimpl.ShiftHeap), true\n"
)

// MaterializeTItemsSpec is the edit that makes the typed library read the children of a shared list by
// materializing them (TKids). Applied through GoLibPatchEnv.
func MaterializeTItemsSpec() string {
	return LibEditSpec(mutanttest.Edit{
		File: "pkg/runtime/libgo/action_value_lib.go",
		Old:  "\tif _, shared := x.(*TRun); shared {\n\t\treturn nil, false\n",
		New:  "\tif r, shared := x.(*TRun); shared {\n\t\treturn r.TKids(), true\n",
	})
}

// MaterializeRetypeSpec is the edit that makes a conversion of a shared list materialize its children
// instead of sharing them. Applied through GoLibPatchEnv.
func MaterializeRetypeSpec() string {
	return LibEditSpec(mutanttest.Edit{
		File: "pkg/runtime/libgo/typed.go",
		Old:  "\t\tc := p.newRun(r.TSeq, r.list)\n\t\tc.nt, c.fresh = nt, false\n",
		New:  "\t\tc := p.newRun(r.TSeq, valueimpl.NewChunked(r.TKids()))\n\t\tc.nt, c.fresh = nt, false\n",
	})
}
