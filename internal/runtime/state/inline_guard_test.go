package state

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/inlinetest"
)

// TestStrictHotHelpersInline keeps the helpers that every parse runs inlinable. They sit at or near
// the compiler's inlining budget, so a branch added to one of them silently costs strict parses time.
// The allocators count memory in their refill branches (budget_memory.go) and must stay inlined
// with that addition; the memo chunks and the first-call bit set are counted from their state, so
// Alloc and markSeen carry none. Every call records its recovered errors (RecSince, RecAdd) and
// every recovery one error (PushRecovered), almost always none or one. Every iteration of the loop of
// an Operators Rule asks whether it takes the carry (CanTakeCarry, in the iterative VM's step ExprLoop)
// or takes it (TakeCarry).
func TestStrictHotHelpersInline(t *testing.T) {
	out := string(inlinetest.Decisions(t, "", "."))
	for _, name := range []string{"(*Parser).ExprLoop", "(*Parser).CanTakeCarry", "(*Parser).TakeCarry", "(*Parser).NudBegin", "(*Parser).TriviaBegin", "(*Parser).Mark", "(*Parser).SpendN", "(*Parser).NewNode", "(*Parser).Nodes", "(*Parser).fields", "(*MemoTable).Alloc", "(*firstCalls).markSeen", "(*Parser).RecSince", "(*core).RecAdd", "(*Parser).PushRecovered"} {
		if !strings.Contains(out, "can inline "+name+" with cost") {
			t.Errorf("%s is no longer inlinable", name)
		}
	}
}
