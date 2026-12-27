//go:build !sxir_budget_controls_reference

package engine

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestRecoverySharingReader checks the strict entries that the strict pass of a reader parse with
// recovery enabled keeps for its recovery pass, from the start of the input to the end of the
// strict pass: those of pass-independent rules that its commits prune or store below the commit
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
					var n uint64
					o.ComputeReport = &n
					_, err := prog.ParseWith("main", invalid, o)
					if !isSyntaxErrors(err) {
						t.Fatalf("string parse: %v, want the recovered parse", err)
					}
					return n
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
					var n uint64
					mut.ComputeReport = &n
					gn, err := prog.parseShape(sh, invalid, mut)
					if !isSyntaxErrors(err) {
						t.Fatalf("mutant, %s: %s", sh.name, codegentest.ResultJSON(gn, err))
					}
					if n != want {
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

// TestRecoverySharingReaderAnchors checks the prune of the strict memo in the recovery pass of a
// reader parse, which commits too: the entries at the positions of anchors move into the anchors,
// where a later alternative of a choice finds them below the commit point. The recovery pass
// answers both calls of r at the start from the strict memo, so its own memo holds no entry for r
// there; after the first alternative commits and fails, the second calls r at the start again,
// below the commit point. Every reader parse gives what the string parse gives, in value, errors,
// units, evaluations and memo hits, and the mutant that drops the strict entries at the anchors
// too (ShareAnchorDrop) changes some parse.
func TestRecoverySharingReaderAnchors(t *testing.T) {
	t.Parallel()
	prog, _ := compileReaderCommits(t, "rule main = r? r? (\"a\" xs:item* \"!\" / r \"z\") (\";\" #missing)?\nrule r = z \"y\"\nrule z = \"z\"\nrule item = [a-z]", 1, "guards", "trivia-guards", "dispatch")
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
