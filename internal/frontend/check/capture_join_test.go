package check

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/frontend/types"
)

// Compare the capture merger with the join, including values whose top-level optional/union
// normalization must not be skipped.
func TestCaptureJoinEquivalence(t *testing.T) {
	t.Parallel()
	str := types.TyStringNode
	tuple := types.NodeTy{Value: types.TupleTy{Elems: []types.Ty{str, str}}}
	ts := []types.Ty{types.TyAny, types.TyBottom, types.TyNil, str, types.TyInt, types.TyString, types.NamedTy{Name: "A", Kind: 's'}, types.ListTy{Elem: str},
		types.OptTy{Elem: str}, types.OptTy{Elem: types.OptTy{Elem: str}}, types.JoinTy{Alts: []types.Ty{str, tuple}}, types.JoinTy{Alts: []types.Ty{tuple, str}},
		types.JoinTy{Alts: []types.Ty{str, str, types.TyBottom}}, types.JoinTy{Alts: []types.Ty{types.TyAny, str}}, types.ListTy{Elem: types.OptTy{Elem: str}},
		types.NodeTy{Value: types.ListTy{Elem: types.JoinTy{Alts: []types.Ty{str, tuple}}}}}
	for i, a := range ts {
		for j, b := range ts {
			got := MergeCap([]types.CapIndex{{Name: "x", Paths: [][]int{{0}}, T: a}}, types.CapIndex{Name: "x", Paths: [][]int{{1}}, T: b})
			if want := types.Vjoin(a, b); len(got) != 1 || got[0].T.String() != want.String() || len(got[0].Paths) != 2 {
				t.Fatalf("pair %d/%d: got %v, want %s", i, j, got, want)
			}
		}
	}
}

func TestDuplicateCaptureDiagnosticPositions(t *testing.T) {
	t.Parallel()
	for _, n := range []int{1, 64, 1024} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			line := `rule main = ` + strings.Repeat(`"😀" x:item `, n) + `=> R{X: $x}`
			src := "type R = { X node[string] }\nrule item = k:\"a\" v:(y:\"b\")*\n" + line
			col := utf8.RuneCountInString(line[:strings.Index(line, "X:")]) + 1
			want := fmt.Sprintf("3:%d: cannot use node[(node[string], node[[]node[(node[string],), {\"y\": 0}]]), {\"k\": 0, \"v\": 1}] as node[string] in field X of R", col)
			if got := compileError(t, src); got != want {
				t.Errorf("got %q; want %q", got, want)
			}
		})
	}
}

// A choice counts the alternatives that capture a name, not its captures: a name that one
// alternative captures twice and another not at all may not be made, and a name that every
// alternative captures is made whichever alternative matched.
func TestChoiceCountsAlternativesPerName(t *testing.T) {
	t.Parallel()
	if got := compileError(t, `rule main = (x:"a" x:"b" / "c") "d" => $x.Start`); !strings.Contains(got, "cannot access .Start of *node[string]: the value may be nil") {
		t.Errorf("a name that one alternative captures twice: got %q", got)
	}
	for _, src := range []string{
		`rule main = (x:"a" / x:"b") "c" => $x.Start`,
		`rule main = (x:"a" x:"b" / x:"c") "d" => $x.Start`,
	} {
		mustCompile(t, src)
	}
}
