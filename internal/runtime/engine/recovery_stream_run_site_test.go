//go:build !sxir_budget_controls_reference

package engine_test

import (
	"fmt"
	"strings"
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

// TestStreamTopCallUnits checks that a parse of a valid input counts the same units with recovery
// enabled, with insertion and without, as with recovery off, in every form and on every backend, where
// the call of a recursive start rule could walk its #stream repetition as a run site: the nested calls
// of the rule leave the site not hot, hot with no record of a position that the top call walks, and hot
// with records of them (spec/runtime/parsing.md#run-sites). A nested call at each position walks the
// repetition from there, so the last checks are that these walks keep their records. Recognize builds
// no list: its units grow by the same amount with each piece of the input. The other forms count, in
// addition, exactly the elements of the suffix copies, one unit for each, which a parse does not bound:
// the walk from a position takes the record of the second position after it, before which its sequence
// has no room.
func TestStreamTopCallUnits(t *testing.T) {
	t.Parallel()
	p, err := compileTestSource(`@start
rule main = ("a" main "!" #missing)? xs:item* #stream $$
rule item = "a" ";"? / ("b" ";") #recover(skip=[^;]* ";")`, "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, input string
		hot         int
		turns       bool
	}{
		{"not hot", "a", 1, false},
		{"hot without a record", "aaa", 1, true}, // the walk from 1 turns the site hot and is no walk of a hot site
		{"hot with records", "aaaaaaaa", 1, true},
		{"hot with records at the default span", strings.Repeat("a", 200), 0, true},
		{"hot before a longer rest", "aaa;aaa;b;aa", 1, true},
	} {
		first := map[string]passOutcome{}
		for _, b := range streamBackends {
			for _, e := range streamEntries {
				var want passOutcome
				for i, opts := range [][]engine.ParseOption{{engine.WithoutRecovery()}, nil, {engine.WithMissingTokens(8)}} {
					stats := new(state.HotStats)
					o := e.run(p.OnBackend(b).WithTuning(state.Tuning{RunHot: c.hot, Stats: stats}), c.input, opts...)
					if turned := stats.RunHotTurns.Load() > 0; turned != c.turns || o.err != "" {
						t.Errorf("%s, %v, %s: the site turned hot: %v, want %v; error %q", c.name, b, e.name, turned, c.turns, o.err)
					}
					if i == 0 {
						want = o
					} else if o != want {
						t.Errorf("%s, %v, %s, options %d: %v, with recovery off %v", c.name, b, e.name, i, o, want)
					}
				}
				if f, ok := first[e.name]; !ok {
					first[e.name] = want
				} else if want != f {
					t.Errorf("%s, %v, %s: %v, closure %v", c.name, b, e.name, want, f)
				}
			}
		}
	}
	// The walks go from the end back. That from n-hot is the first of the hot span, the next turns the
	// site hot, the next two mark and record the positions after them, and each walk from there down to
	// that of the first nested call, from 1, takes a record.
	copies := func(n, hot int) (units uint64) {
		for s := 1; s <= n-hot-4; s++ {
			units += uint64(n - (s + 2))
		}
		return units
	}
	for _, b := range streamBackends {
		for _, hot := range []int{1, 64} {
			var recognized []uint64
			for _, n := range []int{200, 400, 600} {
				q, in := p.OnBackend(b).WithTuning(state.Tuning{RunHot: hot}), strings.Repeat("a", n)
				units := map[string]uint64{}
				for _, e := range streamEntries {
					units[e.name] = e.run(q, in, engine.WithoutRecovery()).units
				}
				recognized = append(recognized, units["recognize"])
				for name, u := range units {
					if want := units["recognize"] + copies(n, hot); name != "recognize" && u != want {
						t.Errorf("%v, hot span %d, %d characters, %s: %d units, want %d", b, hot, n, name, u, want)
					}
				}
			}
			if recognized[1]-recognized[0] != recognized[2]-recognized[1] {
				t.Errorf("%v, hot span %d: %v units to recognize 200, 400 and 600 characters, want equal steps: the nested walks keep no records", b, hot, recognized)
			}
		}
	}
}
