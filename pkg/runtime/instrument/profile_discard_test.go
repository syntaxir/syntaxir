package instrument

import (
	"math"
	"math/rand"
	"testing"
)

// evaluate records an evaluation of the rule at pos and level.
func evaluate(r *ProfileRecorder, rule string, pos, level int) {
	r.Record(enter(rule, 2, pos))
	e := exit(rule, 2, pos, pos+1, true, 1, pos+1)
	e.Level = level
	r.Record(e)
}

// TestProfileDiscardSteps checks that the discards of a stream take steps for the positions passed and the counts
// dropped, and none for the counts that stay: a profile holds two counts at every position of n, and a discard
// each 1024 positions follows another.
func TestProfileDiscardSteps(t *testing.T) {
	const window, most = 1024, 5 // for a position: itself, its two counts, and those once more for the index
	run := func(n int) (all, one int) {
		var pr Profile
		r := pr.Recorder()
		for pos := range n {
			evaluate(r, "a", pos, 0)
			evaluate(r, "b", pos, 1)
		}
		for pos := window; pos <= n; pos += window {
			steps := r.discard(pos)
			all += steps
			if pos > window {
				one = max(one, steps)
			}
			if want := 2 * (n - pos); len(r.seen) != want {
				t.Fatalf("%d counts stay after the discard at %d of %d, want %d", len(r.seen), pos, n, want)
			}
		}
		if len(r.at) != 0 || len(r.below) != 0 {
			t.Fatalf("%d positions and %d counts below the floor stay indexed without counts", len(r.at), len(r.below))
		}
		return all, one
	}
	const n = 32 * window
	all, one := run(n)
	twice, oneOfTwice := run(2 * n)
	if all < n || all > most*n || twice > most*2*n {
		t.Errorf("the discards of %d and %d positions take %d and %d steps, want 1 to %d for each", n, 2*n, all, twice, most)
	}
	if oneOfTwice > one {
		t.Errorf("a discard takes %d steps, and %d with twice the counts", one, oneOfTwice)
	}
}

// TestProfileDiscardMatchesScan checks that a discard drops the counts that a scan over all of them drops, in any
// order of positions, with calls that end below the last discard, and for positions of any distance, sign and
// direction.
func TestProfileDiscardMatchesScan(t *testing.T) {
	type key struct {
		rule       string
		level, pos int
	}
	rules := []string{"a", "b", "c"}
	for seed := range int64(300) {
		rng := rand.New(rand.NewSource(seed))
		var pr Profile
		for parse := range 2 { // the second parse takes over the buffers of the first
			r := pr.Recorder()
			want := map[key]int32{}
			at := -20
			for range 40 {
				for range rng.Intn(20) {
					k := key{rules[rng.Intn(3)], rng.Intn(2), at + rng.Intn(60) - 15}
					evaluate(r, k.rule, k.pos, k.level)
					want[k]++
				}
				pos := at
				switch rng.Intn(12) {
				case 0:
					pos = math.MinInt
				case 1:
					pos -= rng.Intn(30)
				case 2:
					pos += 1 << 40
				case 3:
					if rng.Intn(4) == 0 {
						pos = math.MaxInt
					}
				default:
					at += rng.Intn(12)
					pos = at
				}
				r.Discard(pos)
				for k := range want {
					if k.pos < pos {
						delete(want, k)
					}
				}
				if len(r.seen) != len(want) {
					t.Fatalf("seed %d, parse %d: %d counts stay after the discard at %d, want %d", seed, parse, len(r.seen), pos, len(want))
				}
				for k, n := range want {
					if got := r.seen[profileKey{row: int32(pr.index[k.rule]), level: int32(k.level), pos: k.pos}].n; got != n {
						t.Fatalf("seed %d, parse %d: %+v counts %d after the discard at %d, want %d", seed, parse, k, got, pos, n)
					}
				}
			}
			r.Close()
		}
	}
}
