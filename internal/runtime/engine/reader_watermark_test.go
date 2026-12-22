//go:build !sxir_budget_controls_reference

package engine

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/bytecode"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

// watermarkForm is a grammar of the tests of the watermark, compiled with reader-commits on and the
// settings named off set to 0.
type watermarkForm struct {
	readerCommitForm
	off []string
}

// readerWatermarkForms are grammars whose reader parses with reader-commits on move the watermark far
// enough to prune the memo, the records and the window, on inputs of several thousand units: a
// repetition at the top, a choice whose later alternative reads the units that its anchor keeps
// after the first fails beyond its commit points, in a literal and in a class of multi-byte
// characters, a line-start anchor after the commit point that reads the unit before it, a rule that
// the alternatives of a choice call at its anchor before and after the memo is pruned past it, a scan
// site, the committed call of a repetition in a rule, and recovered errors on lines far below the
// watermark, whose lines and columns are those of the string parse. The calls at the anchor run with the guards
// off, which would skip them, as they read only what the anchor keeps: the two optionals before the
// choice call r at its start, and the second stores the memo entry of r there, which answers the
// later alternative once the prune has moved it into the anchor. (Calls of r inside the first
// alternative would put r's first character among its first characters and refuse the site, and
// calls in lookaheads store entries under other keys.)
var readerWatermarkForms = []watermarkForm{
	{readerCommitForm{"star", "rule main = xs:item* \"!\"\nrule item = [a-z] [0-9]?", nil,
		[]string{strings.Repeat("a1b", 2000) + "!", strings.Repeat("a1b", 2000) + "?", strings.Repeat("é1b\n", 800) + "!"}}, nil},
	{readerCommitForm{"choice", "rule main = \"a\" xs:item* \"!\" / \"b\" item\nrule item = [a-z]", nil,
		[]string{"a" + strings.Repeat("bc", 1500) + "!", "a" + strings.Repeat("bc", 1500) + "?", "bx"}}, nil},
	{readerCommitForm{"class alternative", "rule main = \"\u00e9\" xs:item* \"!\" / [\u00e0-\u00e4] \"y\"\nrule item = [a-z]", nil,
		[]string{"\u00e9" + strings.Repeat("ab", 1500) + "?", "\u00e9" + strings.Repeat("ab", 1500) + "!", "\u00e0y"}}, nil},
	{readerCommitForm{"line start", "rule main = xs:line* ^ \"!\"\nrule line = [a-z]* \"\\n\"", nil,
		[]string{strings.Repeat("ab\n", 1000) + "!", strings.Repeat("ab\n", 1000) + "a!", strings.Repeat("ab\n", 1000)}}, nil},
	{readerCommitForm{"memo at the anchor", "rule main = r? r? (\"a\" xs:item* \"!\" / r \"z\")\nrule r = z \"y\"\nrule z = \"z\"\nrule item = [a-z]", nil,
		[]string{"a" + strings.Repeat("x", 3000) + "?", "a" + strings.Repeat("x", 3000) + "!", "zyzyzyz"}}, []string{"guards", "trivia-guards", "dispatch"}},
	// y is called at the start of the choice, below the commit points of its first alternative, after
	// the record of first calls was pruned past it: for the first time there, and again after a call
	// before the commit points, which the anchor of the choice keeps. The third call there finds the
	// entry that the second stored only if the second was not taken for a first call, so the memo hits
	// tell an anchor that lost the first call (state.CommitDropAnchorFirst).
	{readerCommitForm{"first call at the anchor", "rule main = \"q\" (\"a\" xs:item* \"!\" / y \"b\")\nrule y = \"b\" y / \"c\"\nrule item = [a-z]", nil,
		[]string{"qa" + strings.Repeat("x", 3000) + "?", "qa" + strings.Repeat("x", 3000) + "!", "qbbcb"}}, []string{"guards", "trivia-guards", "dispatch"}},
	{readerCommitForm{"later calls at the anchor", "rule main = \"q\" y? (\"a\" xs:item* \"!\" / y \"b\" / y \"d\")\nrule y = \"b\" y / \"c\"\nrule item = [a-z]", nil,
		[]string{"qa" + strings.Repeat("x", 3000) + "?", "qa" + strings.Repeat("x", 3000) + "!", "qbcbcd"}}, []string{"guards", "trivia-guards", "dispatch"}},
	{readerCommitForm{"scan", "rule main = \"<\" [a-z]* \">\"", nil,
		[]string{"<" + strings.Repeat("abcdefgh", 500) + ">", "<" + strings.Repeat("abcdefgh", 500) + "?"}}, nil},
	{readerCommitForm{"committed call", "rule main = \"<\" r \">\" / \"(\" r\nrule r = xs:item*\nrule item = [a-z] [0-9]?", nil,
		[]string{"<" + strings.Repeat("a1b", 1500) + ">", "<" + strings.Repeat("a1b", 1500) + "?"}}, nil},
	{readerCommitForm{"recovered errors", "rule main = xs:stmt* \"!\"\nrule stmt = ([a-z]+ \";\" \"\\n\") #recover(skip=[^\\n]* \"\\n\")", nil,
		[]string{"ab;\n1x\n\u00e9\u00e9;\n" + strings.Repeat("ab;\n", 1500) + "c\n!", "\u00e9;\n" + strings.Repeat("ab;\n", 1500) + "?"}}, nil},
	{readerCommitForm{"nested lines", "rule main = xs:block*\nrule block = \"{\" ls:line* \"}\"\nrule line = [a-z]+ \";\"", nil,
		[]string{strings.Repeat("{"+strings.Repeat("ab;", 40)+"}", 40), strings.Repeat("{"+strings.Repeat("ab;", 40)+"}", 40) + "{ab"}}, nil},
}

// TestReaderWatermark checks that with reader-commits on, reader parses of inputs long enough to
// prune give what string parses give, with the input that the watermark drops overwritten
// (Tuning.PoisonDropped), and that the watermark has dropped the input: the floor of the reader
// parse of the first input of each form on a VM lies past half of it, and the window holds less than
// half of it.
func TestReaderWatermark(t *testing.T) {
	t.Parallel()
	for _, c := range readerWatermarkForms {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			prog, _ := compileReaderCommits(t, c.src, 1, c.off...)
			readerVariants(t, func(t *testing.T, o ParseOptions) {
				for _, in := range c.inputs {
					checkReaderMatchesString(t, prog, in, o)
				}
				if o.Backend == Closure {
					return
				}
				in := c.inputs[0]
				w := watermarkState(t, prog, in, o)
				if w.floor < len(in)/2 || w.window >= len(in)/2 {
					t.Errorf("%q...: floor %d and a window of %d units of %d, want the floor past half and the window below it", in[:10], w.floor, w.window, len(in))
				}
			})
		})
	}
}

// watermark is the state of the watermark after a reader parse: its floor, the units that its window
// holds, and the most anchors that it held.
type watermark struct{ floor, window, anchors int }

// watermarkState parses in with the rule main as a reader of chunks of 3 bytes, as ParseReaderWith
// does, and returns the state of its watermark.
func watermarkState(t testing.TB, prog *Program, in string, o ParseOptions) watermark {
	t.Helper()
	active, _, control, err := prog.admitParse(prog.ResolveStart("main"), o, optionsFamily(o), false, chunkSource())
	if err != nil {
		t.Fatal(err)
	}
	p := state.AcquirePooledParser(&active.sharedProgram)
	defer p.ReleaseBatchScratch()
	p.SetReaderInput(&budgetStreamReader{chunks: chunks(in, 3)}, o.Unit, control, int(state.ResolveInput(o.Limits.Input)))
	control.AttachMemory(p)
	p.MaxDepth, _ = state.DepthLimit(o, o.Backend)
	p.DeferMemo = true
	o.Tune.PoisonDropped = true
	p.SetTuning(o.Tune)
	_, _ = active.Run(p, o.Backend, prog.ResolveStart("main"))
	return watermark{p.Floor, len(p.Bs) + len(p.In), p.MaxAnchors()}
}

// readerDiffers reports whether a reader parse of in, in chunks of 3 bytes, differs from the string
// parse: in its node or error, in its units, or in the evaluations and memo hits of its rules. The
// units of a call are those of its evaluation whether the memo answers it or not, so only the
// evaluations tell a memo entry that the parse lost.
func readerDiffers(prog *Program, in string, o ParseOptions) bool {
	var wantUnits, units uint64
	var wantProf, prof instrument.Profile
	o.Expectations, o.ComputeReport, o.Profiles = true, &wantUnits, []*instrument.Profile{&wantProf}
	n, err := prog.ParseWith("main", in, o)
	want := codegentest.ResultJSON(n, err)
	o.ComputeReport, o.Profiles = &units, []*instrument.Profile{&prof}
	gn, gerr := prog.parseShape(readerShapes[2], in, o)
	w, g := wantProf.Snapshot(), prof.Snapshot()
	return codegentest.ResultJSON(gn, gerr) != want || units != wantUnits || g.Evals != w.Evals || g.MemoHits != w.MemoHits
}

// TestReaderWatermarkMutants checks that the reader parses of the watermark forms tell each mutant
// of the watermark (state.Tuning.CommitMut) from the watermark: dropping the unit before the commit
// point, keeping none of the units of the anchors of choices, and dropping the memo entries at the
// anchors' positions each change some parse of the forms.
func TestReaderWatermarkMutants(t *testing.T) {
	t.Parallel()
	mutants := []struct {
		name string
		mut  int
	}{{"unit before", state.CommitDropBefore}, {"kept units", state.CommitDropKept}, {"anchor memo", state.CommitDropAnchorMemo}, {"anchor first calls", state.CommitDropAnchorFirst}}
	progs := make([]*Program, len(readerWatermarkForms))
	for i, c := range readerWatermarkForms {
		progs[i], _ = compileReaderCommits(t, c.src, 1, c.off...)
	}
	for _, m := range mutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			var caught []string
			for i, c := range readerWatermarkForms {
				for _, b := range []Backend{Bytecode, BytecodeIterative} {
					for _, u := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
						o := ParseOptions{Backend: b, Unit: u}
						o.Tune.CommitMut = m.mut
						for _, in := range c.inputs {
							if readerDiffers(progs[i], in, o) {
								caught = append(caught, fmt.Sprintf("%s %s/%s", c.name, b, u))
							}
						}
					}
				}
			}
			if len(caught) == 0 {
				t.Errorf("no parse of the watermark forms tells the mutant from the watermark")
			}
			t.Logf("caught by %v", slices.Compact(caught))
		})
	}
}

// TestReaderFloor checks the run-time floor on modules built by hand from the compiler's: each loads,
// and its reader parse, which reads below the commit point what no anchor keeps, ends with the error
// of invalid bytecode on both VMs and in both units, never with a read out of range, while its string
// parse, which commits nothing, runs.
//
//   - A move to an anchored register, the start of a repetition that committed, which the load rule
//     accepts, after which the parse reads at the start, which its anchor keeps no unit of.
//   - A later alternative of a choice that reads past the units that its anchor keeps, made by
//     turning the first literal of the alternative into that of the first alternative, so that the
//     module commits a repetition that the compiler would not.
//   - An anchor of a choice that keeps none of the units that its later alternative reads.
func TestReaderFloor(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, src, in string
		patch         func(t *testing.T, m *bytecode.Module)
	}{
		{"reset to the start of a repetition", "rule main = \"<\" xs:item* \">\"\nrule item = [a-z]", "<abc?",
			func(t *testing.T, m *bytecode.Module) {
				f := m.Flows[0]
				i := lastOp(t, f, bytecode.FlowReset)
				a := opsOf(f, bytecode.FlowAnchor)
				// The innermost anchor is the repetition's, and the POS after it saves its start: the
				// reset of a failed iteration becomes a SETPOS to that start.
				f.Code[i] = bytecode.FlowInstr{Op: bytecode.FlowSetPos, Args: []int{f.Code[a[len(a)-1]+1].Dst[0]}}
			}},
		{"later alternative past its units", "rule main = \"a\" xs:item* \"!\" / \"c\" \"b\" \"x\" \"y\" \"w\"\nrule item = [a-z]", "abxywv?",
			func(t *testing.T, m *bytecode.Module) {
				f := m.Flows[0]
				lits := opsOf(f, bytecode.FlowMatchLitNode)
				guards := opsOf(f, bytecode.FlowGuardLitJump)
				a := f.Code[lits[0]].Imm.(bytecode.FlowLitNodeOf)
				ga := f.Code[guards[0]].Imm.(bytecode.FlowLitGuardTestOf)
				for _, i := range lits {
					if m.Strings[f.Code[i].Imm.(bytecode.FlowLitNodeOf).Lit.Str] == "c" {
						f.Code[i].Imm = a
					}
				}
				for _, i := range guards {
					if f.Code[i].Imm.(bytecode.FlowLitGuardTestOf).Guard.Rune == 'c' {
						f.Code[i].Imm = ga
					}
				}
			}},
		{"anchor of a choice keeping nothing", "rule main = \"a\" xs:item* \"!\" / \"b\" \"z\"\nrule item = [0-9]", "a12?",
			func(t *testing.T, m *bytecode.Module) {
				f := m.Flows[0]
				for _, i := range opsOf(f, bytecode.FlowAnchor) {
					f.Code[i].Imm = bytecode.FlowKeepOf{}
				}
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			prog, _ := compileReaderCommits(t, c.src, 1)
			loaded := saveAndLoad(t, prog)
			m := loaded.Module()
			c.patch(t, m)
			crafted, _, err := LoadProgram(encodeCompiled("", CompiledParse, m, nil))
			if err != nil {
				t.Fatalf("the crafted module does not load: %v\n%s", err, m.Disassemble())
			}
			for _, b := range []Backend{Bytecode, BytecodeIterative} {
				for _, u := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
					o := ParseOptions{Backend: b, Unit: u}
					if _, err := crafted.ParseWith("main", c.in, o); err != nil && strings.Contains(err.Error(), "invalid bytecode") {
						t.Errorf("%s/%s string parse of %q: %v", b, u, c.in, err)
					}
					for _, sh := range readerShapes {
						_, err := crafted.parseShape(sh, c.in, o)
						if err == nil || !strings.Contains(err.Error(), "invalid bytecode") || !strings.Contains(err.Error(), "below the commit point") {
							t.Errorf("%s/%s %s reader parse of %q: %v, want the error of invalid bytecode below the commit point\n%s", b, u, sh.name, c.in, err, m.Disassemble())
						}
					}
				}
			}
		})
	}
}

// opsOf returns the indexes of the instructions of f with the operation op.
func opsOf(f *bytecode.Flow, op bytecode.FlowOp) []int {
	var out []int
	for i, in := range f.Code {
		if in.Op == op {
			out = append(out, i)
		}
	}
	return out
}

// lastOp returns the index of the last instruction of f with the operation op.
func lastOp(t *testing.T, f *bytecode.Flow, op bytecode.FlowOp) int {
	t.Helper()
	is := opsOf(f, op)
	if len(is) == 0 {
		t.Fatalf("no %s", op)
	}
	return is[len(is)-1]
}
