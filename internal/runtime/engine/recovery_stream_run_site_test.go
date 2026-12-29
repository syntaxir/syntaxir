//go:build !sxir_budget_controls_reference

package engine_test

import (
	"fmt"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// streamEntries are the entry points of a parse of a start rule with a #stream repetition: those of a
// batch parse and the stream.
var streamEntries = append(passEntries[:len(passEntries):len(passEntries)], passEntry{
	"stream", func(p *engine.Parser, input string, opts ...engine.ParseOption) passOutcome {
		var u uint64
		return outcomeOf(value.Node{}, p.ParseStream(&smallReads{s: input}, func(value.Node) error { return nil }, withUnits(&u, opts)...), u)
	}})

// TestStreamRecoveryRunSite checks that the streaming repetition of the top call of a recursive start
// rule is no walk of its run site on any backend: calls of the rule from its prefix walk the
// repetition over the same input before, which turns the site hot, and the top call still takes every
// element itself, so the backends count the same units and the passes record and resume checkpoints. The
// element inserts no token, as a repetition whose element does is no run site.
func TestStreamRecoveryRunSite(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(`@start
rule main = ("a" main "!")? xs:item* #stream $$
rule item = "a" ";"? / ("b" ";") #recover(skip=[^;]* ";")`, "main")
	if err != nil {
		t.Fatal(err)
	}
	stats := new(state.HotStats)
	for _, in := range []string{"aaaaaaaa", "aa;aaa;aa", "aaaab", "aaaabx;aa", "aaabaab;a", "aaaaq"} {
		first := map[string]passOutcome{}
		for _, b := range streamBackends {
			q := p.OnBackend(b).WithTuning(state.Tuning{RunHot: 1, Stats: stats})
			for _, opts := range [][]engine.ParseOption{recovering, append(recovering[:len(recovering):len(recovering)], engine.WithoutRecovery())} {
				for _, e := range streamEntries {
					key := fmt.Sprint(e.name, len(opts))
					o := e.run(q, in, opts...)
					if f, ok := first[key]; !ok {
						first[key] = o
					} else if o != f {
						t.Errorf("%v, %q, %s with %d options: %v, closure %v", b, in, e.name, len(opts), o, f)
					}
				}
			}
			if s, bt := streamed(q, in, recovering...), batched(q, in, recovering...); !s.equal(bt) {
				t.Errorf("%v, %q: the stream delivers %v, the batch parse returns %v", b, in, s, bt)
			}
		}
	}
	if stats.RunHotTurns.Load() == 0 {
		t.Error("no walk turned the run site hot")
	}
}
