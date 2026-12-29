package print_test

import (
	"encoding/json"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// lengthLimitTS lowers the longest list of the TypeScript library to 3 elements, so that an action which
// builds a list of 6 elements from lists of 3 must end with the length-limit error. The real limit is 2^32−1,
// which no TypeScript parse reaches within memory.
var lengthLimitTS = mutanttest.Edit{
	File: "internal/backend/codegen/typescript/lib/lib.ts",
	Old:  "const maxListLen = 4294967295;",
	New:  "const maxListLen = 3;",
}

// TestTSListLengthLimitOnAction checks that a TypeScript action that builds a list longer than the longest list
// ends the parse with the length-limit error, as the Go parser does. The concat of the list with itself
// builds the 6-element list from two 3-element lists, which is over the patched limit; the unpatched control
// builds the same list without error.
func TestTSListLengthLimitOnAction(t *testing.T) {
	node := tooltest.RequireNode(t)
	const grammar = "rule main = m $$\nrule m = t:x+ => concat($t, $t)\nrule x = \"a\" => 1\n"
	const input = "aaa"

	control := runTSMaterialize(t, node, grammar, []string{input})
	if control[0].Err != "" {
		t.Fatalf("control (unpatched limit): got error %q, want none", control[0].Err)
	}

	data, err := json.Marshal(lengthLimitTS)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(codegentest.TSLibPatchEnv, string(data))
	reports := runTSMaterialize(t, node, grammar, []string{input})
	if !strings.Contains(reports[0].Err, "list too long") {
		t.Fatalf("patched limit: got error %q, want the length-limit error", reports[0].Err)
	}
}

// TestTSListLengthLimitOnWalk checks the length-limit error of a walk of a run site that joins a list longer than
// the longest list, here lowered to 50 elements: each item takes the rest of the run, whose walk takes the record of
// a walk before it. With the limit of the language the same parse has no error.
func TestTSListLengthLimitOnWalk(t *testing.T) {
	node := tooltest.RequireNode(t)
	inputs := aInputs([]int{200})
	if r := runTSMaterializeIn(t, node, lenTSGrammar, inputs, "plain")[0]; r.Err != "" {
		t.Fatalf("control (unpatched limit): got error %q, want none", r.Err)
	}
	data, err := json.Marshal(mutanttest.Edit{File: "internal/backend/codegen/typescript/lib/lib.ts", Old: "const maxListLen = 4294967295;", New: "const maxListLen = 50;"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(codegentest.TSLibPatchEnv, string(data))
	if r := runTSMaterializeIn(t, node, lenTSGrammar, inputs, "plain")[0]; !strings.Contains(r.Err, "list too long") {
		t.Fatalf("patched limit: got error %q, want the length-limit error", r.Err)
	}
}
