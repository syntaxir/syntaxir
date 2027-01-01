package typedlower_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// TestLoweredTableIsChecked checks that a build without the verification after every pass fails where the lowering
// makes a rule that leaves elements on a scratch stack, with an error that names the step, the function and the
// condition, and that the same build completes with the lowering as it is. The rule lists makes two lists of one type,
// whose elements are on the stack against the order of the lists: only the parts of one list follow each other.
func TestLoweredTableIsChecked(t *testing.T) {
	codegentest.PinOrdinary(t)
	g, err := enginetest.Parse(`type W = node[string]
type Out = { Words []W; More []W }
@start
rule main Out = o:(dot / lists) $$ => $o
rule lists Out = "<" a:word ":" bs:(w:word ",")* ">" => Out{Words: list($a), More: map($bs, (x) => x.$w)}
rule dot Out = first:word rest:("," w:word)* ";" => Out{Words: concat(list($first), map($rest, (x) => x.$w))}
rule word W = ([a-z]+) #atomic`)
	if err != nil {
		t.Fatal(err)
	}
	build := func(cut bool) error {
		defer typedlower.SetCutStacks(cut)()
		_, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "p", Types: true, Opt: map[string]int{typedlower.TypedLowering: 1}})
		return err
	}
	if err := build(true); err != nil {
		t.Fatalf("the lowering as it is: %v", err)
	}
	err = build(false)
	if err == nil {
		t.Fatal("the build completes where a rule leaves elements on a scratch stack")
	}
	for _, want := range []string{"internal error", typedlower.PassRules, "func ", "leaves elements on the stack of []W"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error lacks %q: %v", want, err)
		}
	}
}
