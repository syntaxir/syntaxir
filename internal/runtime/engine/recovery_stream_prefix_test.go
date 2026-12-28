//go:build !sxir_budget_controls_reference

package engine_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestStreamRecoveryPrefixMemory checks that the memory count of a stream holds the text that the start
// rule built before its #stream repetition, and reads after it, at the end of the strict pass, long
// after the commits that follow the prefix, and at the start of the recovery pass
// (spec/runtime/streaming.md#memory): both counts grow with the text.
func TestStreamRecoveryPrefixMemory(t *testing.T) {
	if !state.StreamPrefixIsolation {
		t.Skip("the reference build does not separate the prefix")
	}
	t.Parallel()
	p, err := compileTestSource(`var v string
@start
rule main = h:name {v := text($h)} ":" item* #stream {v != ""} $$
rule name = [a-z]+
rule item = "a" ";" #missing`, "main")
	if err != nil {
		t.Fatal(err)
	}
	// Both texts are longer than a text snapshot, so each is copied by itself.
	const short, long = 2000, 42000
	for _, b := range streamBackends {
		count := func(n int) (st state.HandoffStats) {
			input := strings.Repeat("n", n) + ":" + strings.Repeat("a;", 3000) + "aa;"
			opts := append(recovering[:len(recovering):len(recovering)], engine.WithLimits(runtime.Limits{Memory: 1 << 30}))
			err := p.OnBackend(b).WithTuning(state.Tuning{Handoff: &st}).ParseStream(strings.NewReader(input), func(value.Node) error { return nil }, opts...)
			if !isSyntaxErrors(err) {
				t.Fatalf("%v: %v", b, err)
			}
			return st
		}
		s, l := count(short), count(long)
		// The buffers of the input differ by less than half of the difference of the texts.
		if least := uint64(long-short) / 2; l.Strict < s.Strict+least || l.Recovery < s.Recovery+least {
			t.Errorf("%v: counts %d and %d with a prefix of %d bytes, %d and %d with one of %d", b, s.Strict, s.Recovery, short, l.Strict, l.Recovery, long)
		}
	}
}
