//go:build !sxir_budget_controls_reference

package engine

import (
	"errors"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestRecoverySharingReader checks the strict entries that the strict pass of a reader parse with
// recovery enabled keeps for its recovery pass, from the start of the input to the end of the
// strict pass: those of adoptable rules that its commits prune or store below the commit
// point. The grammar calls name twice at each statement, so the strict pass stores its entries,
// and the recovery pass reads them on its first calls. Over an input whose watermark prunes the
// memo many times:
//   - the hand-off saves units: the string parse with it spends fewer than without it;
//   - every shape of reader, an io.ReaderAt read again among them, gives what the string parse
//     gives, in value, errors and units;
//   - the kept entries count against the memory limit: the memory count at the hand-off of the
//     parse of an io.ReaderAt, which keeps no input, is higher than that of the mutant that keeps
//     no entry at commits;
//   - that mutant (ShareCommitDrop) makes the reader parses spend more units than the string parse.
func TestRecoverySharingReader(t *testing.T) {
	t.Parallel()
	prog, _ := compileReaderCommits(t, "rule main = xs:stmt* $$\nrule stmt = name \".\" / name \";\" #missing \"\\n\"?\nrule name = letter digit\nrule letter = [a-z]\nrule digit = [0-9]", 1)
	invalid := strings.Repeat("a1;\n", 4000) + "a1\nb2" + strings.Repeat("a1;\n", 4)
	at := readerShapes[len(readerShapes)-1]
	if at.chunks != nil {
		t.Fatal("the last reader shape is not the io.ReaderAt one")
	}
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		for _, u := range []input.PositionUnit{input.Bytes, input.CodePoints} {
			t.Run(b.String()+"/"+u.String(), func(t *testing.T) {
				o := ParseOptions{Backend: b, Unit: u, MissingTokens: 8, Expectations: true}
				units := func(o ParseOptions) uint64 {
					var n runtime.ComputeReport
					o.ComputeReport = &n
					_, err := prog.ParseWith("main", invalid, o)
					if !isSyntaxErrors(err) {
						t.Fatalf("string parse: %v, want the recovered parse", err)
					}
					return n.Units
				}
				off := o
				off.Tune.ShareMut = state.ShareOff
				if on, none := units(o), units(off); on >= none {
					t.Errorf("string parse: %d units with the hand-off, %d without, want fewer", on, none)
				}

				checkReaderMatchesString(t, prog, invalid, o)

				strictMemory := func(o ParseOptions) uint64 {
					var st state.HandoffStats
					o.Tune.Handoff = &st
					o.Limits.Memory = 1 << 40
					if _, err := prog.parseShape(at, invalid, o); !isSyntaxErrors(err) {
						t.Fatalf("io.ReaderAt parse: %v, want the recovered parse", err)
					}
					if st.Handed == 0 {
						t.Fatalf("io.ReaderAt parse handed no entry (%+v)", st)
					}
					return st.Strict
				}
				mut := o
				mut.Tune.ShareMut = state.ShareCommitDrop
				if kept, dropped := strictMemory(o), strictMemory(mut); kept <= dropped {
					t.Errorf("memory count at the hand-off: %d with the kept entries, %d without, want more", kept, dropped)
				}

				want := units(o)
				differs := 0
				for _, sh := range readerShapes {
					var n runtime.ComputeReport
					mut.ComputeReport = &n
					gn, err := prog.parseShape(sh, invalid, mut)
					if !isSyntaxErrors(err) {
						t.Fatalf("mutant, %s: %s", sh.name, codegentest.ResultJSON(gn, err))
					}
					if n.Units != want {
						differs++
					}
				}
				if differs == 0 {
					t.Errorf("mutant dropping the strict entries at commits: every reader parse spends the %d units of the string parse", want)
				}
			})
		}
	}
}

// TestRecoverySharingReaderMemory checks that the strict entries that a reader parse keeps for its
// recovery pass are a cache under a memory limit. Take a limit under which the parse that keeps no
// entry recovers (the mutant ShareCommitDrop) and the mutant that releases the kept entries only
// with the kept units (ShareKeptStop) does not: the parse of an io.ReaderAt, which keeps no units,
// and that of a reader in chunks, which keeps them, release the entries, recover and give the value
// and errors of the parse that keeps no entry, with more units than the string parse without a
// limit, which reads the entries, and the mutant stops for memory.
//
// Only the strict pass releases, so the case has its largest count there: after the statements it
// tries the second alternative of end, which stores an entry of cell at each of many positions and
// fails. The recovery pass inserts the "." of the first alternative and stores none of them.
func TestRecoverySharingReaderMemory(t *testing.T) {
	t.Parallel()
	prog, _ := compileReaderCommits(t, `rule main = xs:stmt* end $$
rule stmt = name "." / name ";" "\n"?
rule name = letter digit
rule end = "=" "." #missing rest / "=" &(pair+ "!") rest
rule rest = "x"* #atomic
rule pair = cell "?" / cell
rule cell = "x" digit? / "y" #missing "z"
rule letter = [a-z]
rule digit = [0-9]`, 1)
	invalid := strings.Repeat("a1;\n", 1500) + "=" + strings.Repeat("x", 12000)
	shapes := []readerShape{readerShapes[2], readerShapes[len(readerShapes)-1]}
	if shapes[0].chunks == nil || shapes[1].chunks != nil {
		t.Fatal("the reader shapes are not a reader in chunks and an io.ReaderAt")
	}
	caught := 0
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		for _, u := range []input.PositionUnit{input.Bytes, input.CodePoints} {
			o := ParseOptions{Backend: b, Unit: u, MissingTokens: 8, Expectations: true}
			var freeReport runtime.ComputeReport
			o.ComputeReport = &freeReport
			if _, err := prog.ParseWith("main", invalid, o); !isSyntaxErrors(err) {
				t.Fatalf("%s/%s, string parse: %v, want the recovered parse", b, u, err)
			}
			free := freeReport.Units
			for _, sh := range shapes {
				run := func(mut int, memory uint64) (string, uint64, error) {
					q := o
					var n runtime.ComputeReport
					q.ComputeReport = &n
					q.Tune.ShareMut = mut
					q.Limits.Memory = memory
					gn, err := prog.parseShape(sh, invalid, q)
					return codegentest.ResultJSON(gn, err), n.Units, err
				}
				// least returns the least memory limit under which the parse under the mutant mut
				// recovers.
				least := func(mut int) uint64 {
					lo, hi := uint64(1), uint64(1)<<40
					if _, _, err := run(mut, hi); !isSyntaxErrors(err) {
						t.Fatalf("%s/%s, %s, mutant %d: %v, want the recovered parse", b, u, sh.name, mut, err)
					}
					for lo < hi {
						if m := lo + (hi-lo)/2; func() bool { _, _, err := run(mut, m); return isSyntaxErrors(err) }() {
							hi = m
						} else {
							lo = m + 1
						}
					}
					return hi
				}
				// Below the least limit of the mutant that releases the entries only with the units,
				// and at or above that of the parse that keeps no entry, the entries pass the limit
				// and the parse must release them alone.
				none, stop := least(state.ShareCommitDrop), least(state.ShareKeptStop)
				where := b.String() + "/" + u.String() + ", " + sh.name
				t.Logf("%s: least memory %d without kept entries, %d releasing them with the units", where, none, stop)
				if none >= stop {
					continue
				}
				m := stop - 1
				want, _, _ := run(state.ShareCommitDrop, m)
				got, n, err := run(0, m)
				if !isSyntaxErrors(err) || got != want {
					t.Errorf("%s, memory %d: %s, without kept entries %s", where, m, got, want)
				}
				if n <= free {
					t.Errorf("%s, memory %d: %d units, no more than the %d of the string parse without a limit, so it kept the entries", where, m, n, free)
				}
				var le *runtime.LimitError
				if _, _, err := run(state.ShareKeptStop, m); errors.As(err, &le) && le.Kind == runtime.LimitMemory {
					caught++
				} else {
					t.Errorf("%s, memory %d: the mutant releasing the entries with the units gives %v, want a memory stop", where, m, err)
				}
			}
		}
	}
	if caught == 0 {
		t.Error("no reader parse tells the mutant releasing the kept entries only with the kept units")
	}
}

// TestRecoverySharingReaderAnchors checks the prune of the strict memo in the recovery pass of a
// reader parse, which commits too: the entries at the positions of anchors move into the anchors,
// where a later alternative of a choice finds them below the commit point. The recovery pass
// answers the call of r at the start, whose memoization is deferred, from the strict memo and stores
// nothing for it, so its own memo holds no entry for r there; after the first alternative commits and
// fails, the second calls r at the start again, below the commit point, and takes the strict entry. Every reader parse gives what the string parse gives, in value, errors,
// units, evaluations and memo hits, and the mutant that drops the strict entries at the anchors
// too (ShareAnchorDrop) changes some parse.
func TestRecoverySharingReaderAnchors(t *testing.T) {
	t.Parallel()
	prog, _ := compileReaderCommits(t, "rule main = r? (\"a\" xs:item* \"!\" / r \"z\") (\";\" #missing)?\nrule r = z \"y\"\nrule z = \"z\"\nrule item = [a-z]", 1, "guards", "trivia-guards", "dispatch")
	inputs := []string{"a" + strings.Repeat("x", 3000) + "?", "zy" + "a" + strings.Repeat("x", 3000) + "?"}
	caught := 0
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		for _, u := range []input.PositionUnit{input.Bytes, input.CodePoints} {
			o := ParseOptions{Backend: b, Unit: u, MissingTokens: 8}
			for _, in := range inputs {
				checkReaderMatchesString(t, prog, in, o)
				if readerDiffers(prog, in, o) {
					t.Errorf("%s/%s, input of %d units: the reader parse differs from the string parse", b, u, len(in))
				}
				mut := o
				mut.Tune.ShareMut = state.ShareAnchorDrop
				if readerDiffers(prog, in, mut) {
					caught++
				}
			}
		}
	}
	if caught == 0 {
		t.Error("no reader parse tells the mutant dropping the strict entries at the anchors")
	}
}
