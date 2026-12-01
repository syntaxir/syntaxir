package print_test

import (
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/elaborate"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// operatorMemoryScript prints the memory that a parse of n applications of "+" counts: the smallest
// memory limit under which it succeeds.
const operatorMemoryScript = `import * as p from "./parser.ts";
const s = "1" + "+1".repeat(N);
const ok = (memory: number): boolean => !(p.parseWithOptions(s, { limits: { memory } }).error instanceof p.ParseInterruptionError);
if (!ok(0)) throw new Error("the parse is interrupted without a memory limit");
let lo = 1, hi = 1 << 30;
while (lo < hi) {
  const mid = Math.floor((lo + hi) / 2);
  if (ok(mid)) hi = mid;
  else lo = mid + 1;
}
console.log(lo);
`

// TestOperatorTerminalsTSMemory checks the setting operator-terminals on the generated TypeScript parser:
// the memory that a parse counts with the setting on is at most that with it off, and an action that does
// not read the operator counts less than one that does, which builds the same node from the operator:
// the application builds no node for an operator that nothing reads.
func TestOperatorTerminalsTSMemory(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	for _, n := range []int{8, 512} {
		var mem [4]int
		k := 0
		for _, act := range []string{"P{L: $op, R: $rhs}", "P{L: $lhs, R: $rhs}"} {
			g, err := parseTest("type P = { L _; R _ }\nrule main = e !.\nrule e = #operators {\n    operand [0-9]\n    level { infix left \"+\" => " + act + " }\n}\n")
			if err != nil {
				t.Fatal(err)
			}
			for _, noOpt := range [][]string{nil, {elaborate.OperatorTerminals}} {
				script := strings.Replace(operatorMemoryScript, "N", strconv.Itoa(n), 1)
				out := codegentest.RunTSGrammarScriptWith(t, g, script, common.GenOptions{Start: "main", NoOpt: noOpt})
				if mem[k], err = strconv.Atoi(strings.TrimSpace(out)); err != nil {
					t.Fatalf("%s: %q", act, out)
				}
				k++
			}
		}
		t.Logf("%d operators: reads on, off, unread on, off: %v", n, mem)
		for k := 0; k < 4; k += 2 {
			if mem[k] > mem[k+1] {
				t.Errorf("%d operators: memory %d with operator-terminals on, %d off (%v)", n, mem[k], mem[k+1], mem)
			}
		}
		if n == 512 && mem[2] >= mem[0] {
			t.Errorf("%d operators: memory %d where the action does not read the operator, %d where it does", n, mem[2], mem[0])
		}
	}
}
