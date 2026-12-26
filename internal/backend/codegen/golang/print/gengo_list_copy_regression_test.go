package print_test

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestSkipListContentsUnplaced checks the contents of the lists of a walk that placed nothing (#397): an
// item's list is the rest of the run, so the lengths of the items are n, n-1, ..., 1 in a Node parse.
func TestSkipListContentsUnplaced(t *testing.T) {
	passed, out := codegentest.GeneratedCheck(t, codegentest.ListContentsGrammar, codegentest.ListContentsTest,
		[]int{10, 100}, common.GenOptions{})
	if !passed {
		t.Fatalf("the list contents differ from the rests of the run:\n%s", out)
	}
}

// TestTypedListCopyKeepsElements checks that a typed copy of a lazy list node keeps its elements (#397):
// converting one copy must not leave the other empty.
func TestTypedListCopyKeepsElements(t *testing.T) {
	passed, out := codegentest.GeneratedCheck(t, codegentest.TypedListCopyGrammar, codegentest.TypedListCopyTest,
		[]int{10, 100}, common.GenOptions{Types: true})
	if !passed {
		t.Fatalf("a typed copy of a list came out empty:\n%s", out)
	}
}

// TestLenMaterializesNothing checks that len of the walks of the keyed run reads their length without
// materializing the children (#397, H1): a linear parse that takes len of each walk stays linear.
func TestLenMaterializesNothing(t *testing.T) {
	passed, out := codegentest.LenCheck(t)
	if !passed {
		t.Fatalf("len materializes the walks of the keyed run:\n%s", out)
	}
}

// TestListLengthLimitOnAction checks the LimitLength error of an action that builds a list longer than the
// maximum list length (2^32-1 elements, M3): 32 doublings of a shared list reach 2^32 elements, which
// concat builds without copying the elements, and the parse must end with the length-limit error.
func TestListLengthLimitOnAction(t *testing.T) {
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
