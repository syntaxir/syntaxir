package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// A memoized call of a lowered rule goes through the split memo door of the library: CallMemoBegin and
// CallMemoEnd, which are CallMemo around a body that the generated code runs itself. The library has their
// statements a second time, so the tests and mutants of the other calls say nothing about them. The cases here
// bring a parse to each of their routes.

// splitDoorBegin and splitDoorEnd begin the two functions of the split memo door in call_exec.go.
const (
	splitDoorBegin = "func (p *TParser) CallMemoBegin("
	splitDoorEnd   = "func (p *TParser) CallMemoEnd("
)

// splitDoorCases are the cases made for the split memo door, which typedLoweringCases holds too.
var splitDoorCases = []codegentest.Case{splitMemoHits, splitContextHits, splitMemoErrors, splitContextErrors, splitLookahead, splitGrowths}

// splitMemoHits is the case of a lowered rule called three times at a position: the first call only marks the
// position, the second stores the result, and the third takes it from the memo.
var splitMemoHits = codegentest.Case{Name: "memo hits of a lowered rule", Src: `type W = node[string]
type P = { K W; V W }
type M = { X P }
type J ~ M | P
@start
rule main J = v:val $$ => $v
rule val J = bang / ask / pair
rule bang M = x:pair "!" => M{X: $x}
rule ask M = x:pair "?" => M{X: $x}
rule pair P = k:word "=" v:word => P{K: $k, V: $v}
rule word W = ([a-z]+) #atomic`, Inputs: []string{"a=b!", "a=b?", "a=b", "a=", "a", ""}}

// splitContextHits is the case of a lowered member of the cycle of the leader e. Its result reads the seed of e,
// so the context of the growth keeps it, and the third call of each growth step takes it from there.
var splitContextHits = codegentest.Case{Name: "context hits of a lowered member of a cycle", Src: `type W = node[string]
type B = { L E; R W }
type M = { X B }
type E ~ M | B | W
@start
rule main E = v:e $$ => $v
rule e E = bang / ask / pair / word
rule bang M = x:pair "!" => M{X: $x}
rule ask M = x:pair "?" => M{X: $x}
rule pair B = l:e "+" r:word => B{L: $l, R: $r}
rule word W = ([a-z]+) #atomic`, Inputs: []string{"a", "a+b", "a+b!", "a+b?", "a+b+c", "a+b!+c?", "a+b+", "a+", ""}}

// splitMemoErrors and splitContextErrors are the same with a lowered rule whose result holds a recovered error,
// which the entry of the memo or of the context keeps. The rule that it calls recovers: a rule that does so itself
// is not lowered.
var splitMemoErrors = codegentest.Case{Name: "memo hits of a lowered rule with recovered errors", Src: `type W = node[string]
type P = { K W; V W }
type M = { X P }
type J ~ M | P
@start
rule main J = v:val $$ => $v
rule val J = bang / ask / pair
rule bang M = x:pair "!" => M{X: $x}
rule ask M = x:pair "?" => M{X: $x}
rule pair P = k:word "=" v:word stop => P{K: $k, V: $v}
rule stop node[string] | error = ";" #recover(skip=[.]+)
rule word W = ([a-z]+) #atomic`, Inputs: []string{"a=b;!", "a=b..!", "a=b..?", "a=b..", "a=b;", "a=b", ""}}

var splitContextErrors = codegentest.Case{Name: "context hits of a lowered member with recovered errors", Src: `type W = node[string]
type B = { L E; R W }
type M = { X B }
type E ~ M | B | W
@start
rule main E = v:e $$ => $v
rule e E = bang / ask / pair / word
rule bang M = x:pair "!" => M{X: $x}
rule ask M = x:pair "?" => M{X: $x}
rule pair B = l:e "+" r:word stop => B{L: $l, R: $r}
rule stop node[string] | error = ";" #recover(skip=[.]+)
rule word W = ([a-z]+) #atomic`, Inputs: []string{"a", "a+b;", "a+b..", "a+b..?", "a+b..+c..", "a+b;+c..!", "a+b", ""}}

// splitLookahead is the case of a lowered rule whose result is stored in a lookahead: the call after it, which
// records expectations, must evaluate the rule again.
var splitLookahead = codegentest.Case{Name: "memo entries of a lowered rule from a lookahead", Src: `type W = node[string]
type P = { K W; V W }
@start
rule main P = &pair &pair p:pair $$ => $p
rule pair P = k:word "=" v:word => P{K: $k, V: $v}
rule word W = ([a-z]+) #atomic`, Inputs: []string{"a=b", "ab=cd", "a=b!", "a=", ""}}

// splitGrowths is the case of a lowered member called in a lookahead both before the leader e grows at its position
// and while it grows: the entry of the first, a failure after the whole result of e, says nothing about the second.
var splitGrowths = codegentest.Case{Name: "memo entries of a lowered member from before a growth", Src: `type W = node[string]
type B = { L E; R W }
type E ~ B | W
@start
rule main E = !pair !pair v:e $$ => $v
rule e E = grown / word
rule grown B = &pair p:pair => $p
rule pair B = l:e "+" r:word => B{L: $l, R: $r}
rule word W = ([a-z]+) #atomic`, Inputs: []string{"a", "a+b", "a+b+c", "a+", ""}}

// replaceInLibFunc replaces old with new in the function of src that begins with head, and returns the number of
// copies that it replaced.
func replaceInLibFunc(t *testing.T, src, head, old, new string) (string, int) {
	t.Helper()
	at := strings.Index(src, head)
	if at < 0 {
		t.Fatalf("no function %q", head)
	}
	size := strings.Index(src[at:], "\n}\n")
	if size < 0 {
		t.Fatalf("no end of the function %q", head)
	}
	body := src[at : at+size]
	return src[:at] + strings.ReplaceAll(body, old, new) + src[at+size:], strings.Count(body, old)
}
