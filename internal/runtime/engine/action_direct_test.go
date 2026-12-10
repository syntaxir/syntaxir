package engine

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// captureActions is a grammar whose actions return one of their captures (=> $x): a node, a value
// that travels boxed, and an absent capture; the whole-rule action of its Operators Rule reads $value,
// which is not a capture, and stays evaluated.
// Finish reads such a capture from the frame (state.ActionDirect) where the reference build
// (sxir_reference_action_direct) evaluates the program.
const captureActions = `rule main = (i:item -" "*)* $$
rule item = sized / bang / query / sum
rule sized = n:size ";" => $n
rule bang = w:word "!" => $w
rule query = "?" o:opt => $o
rule sum = "=" e:expr => $e
rule size = w:word => len($w)
rule opt = x:word? => $x
rule expr = #operators {
    operand word
    level { infix left "+" }
} => $value
rule word = [a-z]+ #atomic
`

func TestCaptureActions(t *testing.T) {
	t.Parallel()
	check(t, captureActions,
		ok("", `([])@main`),
		ok("ab;", `([(i:2)])@main`),
		ok("ab! cd;", `([(i:"ab"@word) (i:2)])@main`),
		ok("? ?cd", `([(nil) (i:"cd"@word)])@main`),
		ok("=a+b", `([(i:(lhs:"a"@word op:"+" rhs:"b"@word)@expr)])@main`),
		fails("ab", "syntax error"),
	)
}

// A value that travels boxed and that an action returns from a capture is boxed again with the range of
// the action's input, as the evaluation of the program boxes it: the box that the capture holds keeps
// the range of the capture's rule.
func TestCaptureActionReboxesWithItsRange(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, captureActions)
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		n, err := prog.ParseWith("main", "abc; de;", ParseOptions{Backend: b})
		if err != nil {
			t.Fatalf("%v: %v", b, err)
		}
		var got [][2]int
		for _, item := range n.Elem(0).Elems() {
			v := item.Elem(0)
			if nodes.D(nodes.Stored(v)).Kind() != valueimpl.BoxKind {
				t.Fatalf("%v: the item's value %s is not a box", b, v)
			}
			got = append(got, [2]int{v.Start(), v.End()})
		}
		// The actions of sized cover "abc;" at 0-4 and "de;" at 5-8; the boxes of size cover only the
		// words.
		if want := [][2]int{{0, 4}, {5, 8}}; len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
			t.Errorf("%v: the boxes of the items have the ranges %v, want %v", b, got, want)
		}
	}
}
