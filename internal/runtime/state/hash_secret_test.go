//go:build !sxir_budget_controls_reference

package state_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/runtime"
)

// manyKeysGrammar returns a grammar that calls the rule r at the end of the text under as many keys as
// the text has numbers, each evaluated inside a lookahead. With walks, r walks a run site that is keyed
// by the variable, from every position of the x at the end.
func manyKeysGrammar(walks bool) string {
	var digits strings.Builder
	for i := range 10 {
		fmt.Fprintf(&digits, " / \"%d\" {v := v * 10 + %d}", i, i)
	}
	r := `{v != -7} "."`
	if walks {
		r = `({v != -7} "x")* "y" / ({v != -7} "x")* "."`
	}
	return "var v int = 0\n@start\nrule main = y* r $$\nrule y = &({v := 0} (" + strings.TrimPrefix(digits.String(), " / ") +
		")+ \",\" (num \",\")* r) num \",\"\nrule r = " + r + "\nrule num = [0-9]+\n"
}

// TestNothingDependsOnTheHashSecret checks that the results, the units, the Memory that they need and
// the statistics of parses of a Document are the same under two secrets and under one that gives every
// key one hash, for a memo with more keys at a position than a lookup walks without an index and for the
// records of walks under many keys. It is not parallel, since it sets the secret of the process.
func TestNothingDependsOnTheHashSecret(t *testing.T) {
	const keys = 80
	var text strings.Builder
	for i := range keys {
		fmt.Fprintf(&text, "%d,", i+1)
	}
	for _, walks := range []bool{false, true} {
		end := "."
		if walks {
			end = strings.Repeat("x", 40) + "."
		}
		prog := enginetest.MustCompile(t, manyKeysGrammar(walks))
		for _, b := range []engine.Backend{engine.Bytecode, engine.Closure} {
			// session parses the text, changes a number in the middle, deletes the last one and parses after
			// each edit, and returns what each parse reported.
			session := func(memory uint64) (seen []string, err error) {
				var units uint64
				o := engine.ParseOptions{Backend: b, ComputeReport: &units, Limits: runtime.Limits{Memory: memory}}
				d, err := prog.NewDocumentWith("main", text.String()+end, o)
				if err != nil {
					t.Fatal(err)
				}
				for _, edit := range []func() error{
					func() error { return nil },
					func() error { return d.Edit(text.Len()/2, text.Len()/2+1, "7") },
					func() error { return d.Edit(text.Len()-3, text.Len(), "") },
				} {
					if err := edit(); err != nil {
						t.Fatal(err)
					}
					n, err := d.ParseWith(o)
					if err != nil {
						return nil, err
					}
					seen = append(seen, fmt.Sprintf("%v; %d units; %+v; %+v", n, units, d.Stats(), d.CacheStats()))
				}
				return seen, nil
			}
			// run returns what the session reports and the least Memory limit that lets it end.
			run := func() ([]string, uint64) {
				seen, err := session(runtime.Unlimited)
				if err != nil {
					t.Fatal(err)
				}
				lo, hi := uint64(0), uint64(1<<32)
				for hi-lo > 1 {
					mid := lo + (hi-lo)/2
					_, err := session(mid)
					var limit *runtime.LimitError
					switch {
					case err == nil:
						hi = mid
					case errors.As(err, &limit) && limit.Kind == runtime.LimitMemory:
						lo = mid
					default:
						t.Fatal(err)
					}
				}
				return seen, hi
			}
			var want []string
			var wantMemory uint64
			for i, secret := range [][4]uint64{{1<<40 + 7, 11, 13, 17}, {1<<60 + 12345, 1 << 50, 19, 23}, {}} {
				restore := state.SetHashSecret(secret[0], secret[1], secret[2], secret[3])
				got, memory := run()
				restore()
				if i == 0 {
					want, wantMemory = got, memory
					continue
				}
				if !slices.Equal(got, want) {
					t.Errorf("walks %v, %v: under the secret %v the parses report\n%s\nwant\n%s", walks, b, secret, strings.Join(got, "\n"), strings.Join(want, "\n"))
				}
				if memory != wantMemory {
					t.Errorf("walks %v, %v: under the secret %v the parses need %d bytes, want %d", walks, b, secret, memory, wantMemory)
				}
			}
		}
	}
}
