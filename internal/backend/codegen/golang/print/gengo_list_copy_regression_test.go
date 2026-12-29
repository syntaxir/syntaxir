package print_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// TestSkipListContentsUnplaced checks the contents of the lists of a walk that placed nothing: an
// item's list is the rest of the run, so the lengths of the items are n, n-1, ..., 1 in a Node parse.
func TestSkipListContentsUnplaced(t *testing.T) {
	passed, out := codegentest.GeneratedCheck(t, codegentest.ListContentsGrammar, codegentest.ListContentsTest,
		[]int{10, 100}, common.GenOptions{})
	if !passed {
		t.Fatalf("the list contents differ from the rests of the run:\n%s", out)
	}
}

// TestTypedListCopyKeepsElements checks that a typed copy of a lazy list node keeps its elements:
// converting one copy must not leave the other empty.
func TestTypedListCopyKeepsElements(t *testing.T) {
	passed, out := codegentest.GeneratedCheck(t, codegentest.TypedListCopyGrammar, codegentest.TypedListCopyTest,
		[]int{10, 100}, common.GenOptions{Types: true})
	if !passed {
		t.Fatalf("a typed copy of a list came out empty:\n%s", out)
	}
}

// TestTypedSharedListConverts checks that a typed parser converts a list that the walks of a run site share to a named node
// type, by an action and as the result of a rule declared with the type: item i counts the elements of the converted
// list, n-i.
func TestTypedSharedListConverts(t *testing.T) {
	const test = `package generatedcheck

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
)

var itemCount = regexp.MustCompile("(?i)\"n\":([0-9]+)")

func TestSharedListConverts(t *testing.T) {
	placed := 0
	sxirrt.X_placedHook = func() { placed++ }
	defer func() { sxirrt.X_placedHook = nil }()
	for _, n := range []int{SIZES} {
		v, err := ParseValue(strings.Repeat("a", n))
		if err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var got, want []string
		for _, m := range itemCount.FindAllStringSubmatch(string(b), -1) {
			got = append(got, m[1])
		}
		for i := range n {
			want = append(want, fmt.Sprint(n-i))
		}
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Fatalf("n=%d: the converted lists have the lengths %v, want %v", n, got, want)
		}
	}
	if placed == 0 {
		t.Fatal("the parses placed no list, so no shared list was converted")
	}
}
`
	const rest = "type L = node[_]\ntype T = { N int }\nrule main = xs:item* $$\nrule e = c:\"a\"\n"
	for name, rules := range map[string]string{
		"action": "rule item = &(t:tail) e => T{N: len(L{$t})}\nrule tail = e*",
		"rule":   "rule item = &(t:tail) e => T{N: len($t)}\nrule tail L = e*",
	} {
		t.Run(name, func(t *testing.T) {
			if passed, out := codegentest.GeneratedCheck(t, rest+rules, test, []int{10, 200}, common.GenOptions{Types: true}); !passed {
				t.Fatalf("a shared list does not convert to a named node type:\n%s", out)
			}
		})
	}
}

// TestLenMaterializesNothing checks that len of the walks of the keyed run reads their length without
// materializing the children: a linear parse that takes len of each walk stays linear.
func TestLenMaterializesNothing(t *testing.T) {
	passed, out := codegentest.LenCheck(t)
	if !passed {
		t.Fatalf("len materializes the walks of the keyed run:\n%s", out)
	}
}

// TestLenPlainMaterializesNothing is TestLenMaterializesNothing on the typed plain parser, where the walks place
// their lists.
func TestLenPlainMaterializesNothing(t *testing.T) {
	passed, out := codegentest.LenPlainCheck(t)
	if !passed {
		t.Fatalf("len materializes the walks of the keyed run:\n%s", out)
	}
}

// TestLenMaterializesNothingControl checks that TestLenPlainMaterializesNothing is not vacuous: with each list
// materialized at its walk's end, the len check must reject the parse with the count of children.
func TestLenMaterializesNothingControl(t *testing.T) {
	t.Setenv(codegentest.GoLibPatchEnv, codegentest.MaterializeAtWalkEndSpec())
	passed, out := codegentest.LenPlainCheck(t)
	if passed {
		t.Fatalf("the broken copy passed the len check; the check proves nothing:\n%s", out)
	}
	if strings.Contains(out, "placed no list") {
		t.Fatalf("the control did not reach a placed list:\n%s", out)
	}
	if !strings.Contains(out, "must be 0") {
		t.Fatalf("the broken copy failed for another reason than its materialization:\n%s", out)
	}
}

// listLimitGo is the declaration of the maximum list length in the Go library, which a test lowers.
const listLimitGo = "var maxListLen uint64 = valueimpl.MaxLen\n"

// lowerListLimit lowers the maximum list length of the Go library to limit elements for the parsers that t
// generates, since no parse reaches a list of 2^32 elements in the memory of a test.
func lowerListLimit(t *testing.T, limit int) {
	t.Helper()
	data, err := json.Marshal(mutanttest.Edit{
		File: "pkg/runtime/libgo/skip_runs_lib.go",
		Old:  listLimitGo,
		New:  fmt.Sprintf("var maxListLen uint64 = %d\n", limit),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(codegentest.GoLibPatchEnv, string(data))
}

// TestListLengthLimitOnAction checks the LimitLength error of an action that builds a list longer than the
// maximum list length, here lowered to 3 elements: the doublings of a shared list pass it at the second one, and
// the parse must end with the length-limit error.
func TestListLengthLimitOnAction(t *testing.T) {
	lowerListLimit(t, 3)
	g := doublingGrammar()
	test := `package generatedcheck

import (
	"strings"
	"testing"
)

func TestListLengthLimit(t *testing.T) {
	// Compute and Memory are unlimited, so the length check is the only limit that can end the parse.
	_, err := Parse("a", WithLimits(Limits{Compute: Unlimited, Memory: Unlimited}))
	if err == nil || !strings.Contains(err.Error(), "list too long: more than 2^32−1 elements") {
		t.Fatalf("got %v, want the length-limit error", err)
	}
}
`
	passed, out := codegentest.GeneratedCheck(t, g, test, nil, common.GenOptions{})
	if !passed {
		t.Fatalf("the action's list did not end with the length-limit error:\n%s", out)
	}
}

// TestListLengthLimitOnWalk checks the LimitLength error of a walk of a run site that joins a list longer than the
// maximum list length, here lowered to 50 elements: item takes the rest of the run, whose walk from the third
// position on takes a record. With the limit of the language the same parse has no error.
func TestListLengthLimitOnWalk(t *testing.T) {
	test := `package generatedcheck

import (
	"errors"
	"strings"
	"testing"
)

func TestWalkListLengthLimit(t *testing.T) {
	for _, n := range []int{SIZES} {
		_, err := PARSE(strings.Repeat("a", n))
		var limit *LimitError
		if !errors.As(err, &limit) || limit.Kind != LimitLength {
			t.Fatalf("n=%d: got %v, want the length-limit error", n, err)
		}
	}
}
`
	for _, c := range []struct {
		parse string
		o     common.GenOptions
	}{{"Parse", common.GenOptions{}}, {"ParseValue", common.GenOptions{Types: true}}} {
		t.Run(c.parse, func(t *testing.T) {
			src := strings.ReplaceAll(test, "PARSE", c.parse)
			if passed, out := codegentest.GeneratedCheck(t, codegentest.ListContentsGrammar, src, []int{200}, c.o); passed || !strings.Contains(out, "got <nil>") {
				t.Fatalf("the walks fail with the limit of the language:\n%s", out)
			}
			lowerListLimit(t, 50)
			if passed, out := codegentest.GeneratedCheck(t, codegentest.ListContentsGrammar, src, []int{200}, c.o); !passed {
				t.Fatalf("the walk's list did not end with the length-limit error:\n%s", out)
			}
		})
	}
}

// doublingGrammar builds 32 doublings of a shared list: d32 has 2^32 elements.
func doublingGrammar() string {
	var g strings.Builder
	g.WriteString("rule main = d32 $$\n")
	g.WriteString("rule d0 = c:\"a\" => list($c)\n")
	for k := 1; k <= 32; k++ {
		fmt.Fprintf(&g, "rule d%d = x:d%d => concat($x, $x)\n", k, k-1)
	}
	return g.String()
}

// TestListLengthLimitOrder checks the order of the checks of a sized event that builds a list too long
// (spec/runtime/parsing.md#limits): the length is added to the compute count and checked first, so a
// compute limit below the work reports LimitCompute, not LimitLength.
func TestListLengthLimitOrder(t *testing.T) {
	test := `package generatedcheck

import (
	"strings"
	"testing"
)

func TestListLengthLimitComputeFirst(t *testing.T) {
	_, err := Parse("a", WithLimits(Limits{Compute: 1000}))
	if err == nil || !strings.Contains(err.Error(), "compute limit exceeded") {
		t.Fatalf("got %v, want the compute-limit error first", err)
	}
}
`
	passed, out := codegentest.GeneratedCheck(t, doublingGrammar(), test, nil, common.GenOptions{})
	if !passed {
		t.Fatalf("the length check came before the compute check:\n%s", out)
	}
}

// gatheredLimit is the maximum list length in the tests of gathered lists: more than the elements that a typed parser
// takes from a chunk, since only a longer list can reach the limit of the language.
const gatheredLimit = 300

// TestListLengthLimitOnGatheredLists checks the length of the lists whose elements no push of a list checks: those that
// a fused concat pushes one at a time, and those that a typed parser gathers on a scratch stack, as the field of a
// struct and as the value of a list rule. The repetitions of the first match the same input in lookaheads, so their list
// is longer than the input; a scratch stack holds only what consecutive parts of a rule matched. A list at the limit passes, and a longer one fails with the length that the list would have: of all
// elements pushed one at a time, and of those up to the first argument of concat that passes the limit.
func TestListLengthLimitOnGatheredLists(t *testing.T) {
	const test = `package generatedcheck

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestGathersOnStack checks that the parser makes the list as the case means it to: of the ranges of a scratch stack,
// whose length it checks, or of the elements that a fused concat pushes one at a time.
func TestGathersOnStack(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	found := false
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		found = found || !strings.HasSuffix(f, "_test.go") && regexp.MustCompile("p[.]CheckGathered[(].*[.]Len[(]").Match(text)
	}
	if found != GATHERED {
		t.Errorf("the parser checks a list gathered on a scratch stack: %v, want %v", found, GATHERED)
	}
}

func prefix(n int) int {
	if 2*n > 300 {
		return 2 * n
	}
	return 3 * n
}

func TestGatheredListLimit(t *testing.T) {
	for _, n := range []int{SIZES} {
		_, err := ParseValue(INPUT, WithLimits(Limits{Compute: Unlimited, Memory: Unlimited}))
		want := WANT
		if want <= 300 {
			if err != nil {
				t.Errorf("n=%d: %v", n, err)
			}
			continue
		}
		var limit *LimitError
		if !errors.As(err, &limit) || limit.Kind != LimitLength || limit.Requested != uint64(want) {
			t.Errorf("n=%d: got %v, want the length-limit error of %d elements", n, err, want)
		}
	}
}
`
	const (
		types = "type W = node[string]\ntype P = { N W }\ntype Out = { Items []P }\n"
		parts = "&(a:item*) &(b:item*) c:item*"
		row   = "a:item* \";\" b:item* \";\" c:item*"
		item  = "rule item P = n:word => P{N: $n}\nrule word W = \"a\" #atomic\n"
	)
	for _, c := range []struct{ name, want, grammar string }{
		{"fused", "3 * n", "rule main = " + parts + " $$ => concat(map($a, (e) => e), map($b, (e) => e), map($c, (e) => e))\nrule item = \"a\"\n"},
		{"field", "prefix(n)", types + "rule main Out = " + row + " $$ => Out{Items: concat($a, $b, $c)}\n" + item},
		{"rule", "prefix(n)", types + "@start\nrule main Out = l:list $$ => Out{Items: $l}\nrule list = " + row + " => concat($a, $b, $c)\n" + item},
	} {
		t.Run(c.name, func(t *testing.T) {
			lowerListLimit(t, gatheredLimit)
			input := `strings.Repeat("a", n)`
			if c.name != "fused" {
				input = `strings.Repeat("a", n) + strings.Repeat(";"+strings.Repeat("a", n), 2)`
			}
			passed, out := codegentest.GeneratedCheck(t, c.grammar, strings.NewReplacer("INPUT", input, "WANT", c.want, "GATHERED", fmt.Sprint(c.name != "fused")).Replace(test), []int{100, 101, 200}, common.GenOptions{Types: true, Opt: map[string]int{typedlower.TypedLowering: 1}})
			if !passed {
				t.Fatalf("a gathered list passed the maximum list length:\n%s", out)
			}
		})
	}
}
