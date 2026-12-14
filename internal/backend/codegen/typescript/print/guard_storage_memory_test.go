package print_test

import (
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// guardStorageScript prints the count of a parse that one guard skips many times, as the smallest
// memory limit it succeeds under.
const guardStorageScript = `import * as p from "./parser.ts";
const run = (s: string, memory: number): boolean => !(p.parseWithOptions(s, { limits: { memory } }).error instanceof p.ParseInterruptionError);
const s = "xy" + "b".repeat(4000);
let lo = 1, hi = 1 << 30;
while (lo < hi) {
  const mid = Math.floor((lo + hi) / 2);
  if (run(s, mid)) hi = mid;
  else lo = mid + 1;
}
console.log(String(lo));
`

// TestGuardsTakeNoStorageTS checks on the generated TypeScript parser that a skip by a guard leaves
// the memory count of the evaluation (record 095): the smallest Memory limit under which a parse
// succeeds is equal with the pass guards on and off. The skipped alternative is a sequence that builds
// its value and fails at its first item, before it takes the storage of its elements. The alternative
// calls no rule: generated TypeScript counts its working stacks by their lengths at observations,
// which a skipped call moves.
func TestGuardsTakeNoStorageTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest(`rule main = item* !.
rule item = "x" "y" / "b"
`)
	if err != nil {
		t.Fatal(err)
	}
	on := codegentest.RunTSGrammarScriptWith(t, g, guardStorageScript, common.GenOptions{Start: "main"})
	off := codegentest.RunTSGrammarScriptWith(t, g, guardStorageScript, common.GenOptions{Start: "main", NoOpt: []string{"guards"}})
	if on != off {
		t.Errorf("memory %q with the guards, %q without", on, off)
	}
}
