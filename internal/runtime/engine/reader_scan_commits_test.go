//go:build !sxir_budget_controls_reference

package engine

import (
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// The grammars of the tests of the commit points of scans. In scanChunkGrammar, t is a scan that is
// a commit site and a scan site that no walk turns hot; in scanMinGrammar, the scan has a minimum
// and is no scan site; in scanGuardGrammar, the scan is in a repetition with a minimum of 2, whose
// count guards its commits; in scanHotGrammar, the scan site of r turns hot on the walks that the
// first two alternatives repeat, and the committed walk after "#" then looks up its start.
const (
	scanChunkGrammar = "rule main = \"<\" -(t) \">\" -(t) \"!\"\nrule t = [a-zé]*"
	scanMinGrammar   = "rule main = \"<\" -([a-z]+) \"!\""
	scanGuardGrammar = "rule main = xs:((\",\" -([a-z]*)) #repeat(2, 5)) \"!\""
	scanHotGrammar   = "rule main = (-(r) \"!\" / -(r) \"?\" / \"z\")* \"#\" -(r) \";\"\nrule r = [ab]*"
)

// scanHotInput returns an input of scanHotGrammar whose committed walk of r matches n characters,
// from 22 on.
func scanHotInput(n int) string {
	return strings.Repeat("a", 20) + "?#" + strings.Repeat("a", n) + ";"
}

// scanCommitCases are reader parses with the commit points that they mark, in order: a scan commits
// at the end of each chunk of flow.ScanCommitSpan (1024) characters and at its end, once it has
// reached its minimum and, at a hot scan site, the scan hot span (16). The positions are offsets of
// the input in bytes, and in code points those of cpCommits where they differ.
var scanCommitCases = []struct {
	name, src, in string
	commits       []int
	cpCommits     []int
}{
	{"chunks", scanChunkGrammar, "<" + strings.Repeat("a", 2500) + ">" + strings.Repeat("a", 10) + "!",
		[]int{1 + 1024, 1 + 2048, 1 + 2500, 2502 + 10}, nil},
	// The second scan matches no character and commits at its end.
	{"a chunk that ends where the scan ends", scanChunkGrammar, "<" + strings.Repeat("a", 2048) + ">!",
		[]int{1 + 1024, 1 + 2048, 1 + 2048, 2050}, nil},
	{"no character", scanChunkGrammar, "<>!", []int{1, 2}, nil},
	// A chunk is 1024 characters, of 2 bytes each.
	{"multi-byte characters", scanChunkGrammar, "<" + strings.Repeat("é", 1500) + ">!",
		[]int{1 + 2048, 1 + 3000, 3002}, []int{1 + 1024, 1 + 1500, 1502}},
	{"minimum", scanMinGrammar, "<" + strings.Repeat("a", 1100) + "!", []int{1 + 1024, 1 + 1100}, nil},
	{"minimum not reached", scanMinGrammar, "<!", nil, nil},
	// The scans of the first two iterations, below the minimum of the repetition, commit nothing; that
	// of the third commits at its chunk ends, and the iterations commit at their ends from the second
	// on.
	{"guard of the repetition", scanGuardGrammar, strings.Repeat(","+strings.Repeat("a", 1100), 3) + "!",
		[]int{2 * 1101, 2*1101 + 1 + 1024, 3 * 1101, 3 * 1101}, nil},
	// The committed walk of r commits from its first 16 characters on: not at all over 15, at its end
	// over 16, and at its chunk ends over more. The iteration of main commits at 21.
	{"hot scan below the threshold", scanHotGrammar, scanHotInput(15), []int{21}, nil},
	{"hot scan at the threshold", scanHotGrammar, scanHotInput(16), []int{21, 22 + 16}, nil},
	{"hot scan over chunks", scanHotGrammar, scanHotInput(2100), []int{21, 22 + 1024, 22 + 2048, 22 + 2100}, nil},
}

// scanCommitTrace returns the commit points of a reader parse of in from prog, in order, and the
// error of the parse.
func scanCommitTrace(t *testing.T, prog *Program, in string, o ParseOptions) ([]int, error) {
	t.Helper()
	var trace []int
	o.Tune.Commits = &trace
	_, _, err := commitState(t, prog, in, o, true)
	return trace, err
}

// composedReaderCommits compiles src with reader-commits on, as compileReaderCommits does, and returns
// the program with every fused instruction of its bodies replaced by the instructions it stands for
// (composed), with the number of instructions of each fused operation that it replaced.
func composedReaderCommits(t *testing.T, src string) (*Program, map[bytecode.FlowOp]int) {
	t.Helper()
	prog, m := compileReaderCommits(t, src, 1)
	ops := map[bytecode.FlowOp]int{}
	for _, f := range m.Flows {
		if f != nil {
			compose(f, ops)
		}
	}
	return New(flowSource{Source: prog.src, m: m}), ops
}

// TestReaderScanCommitPoints checks the exact commit points of the scans of reader parses on the VMs,
// in both units, with the instructions that the compiler selects and with each fused instruction
// composed of the instructions it stands for: the scans select SCANCLASSCOMMIT and
// SCANCLASSCOMMITIF, whose commit points must be those of the loop they stand for. A string parse
// marks none.
func TestReaderScanCommitPoints(t *testing.T) {
	t.Parallel()
	fused := map[bytecode.FlowOp]int{}
	for _, c := range scanCommitCases {
		prog, _ := compileReaderCommits(t, c.src, 1)
		plain, ops := composedReaderCommits(t, c.src)
		for op, n := range ops {
			fused[op] += n
		}
		for _, b := range []Backend{Bytecode, BytecodeIterative} {
			for _, u := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
				o := ParseOptions{Backend: b, Unit: u}
				want := c.commits
				if u == sxirinput.CodePoints && c.cpCommits != nil {
					want = c.cpCommits
				}
				for _, p := range []struct {
					name string
					prog *Program
				}{{"fused", prog}, {"composed", plain}} {
					got, err := scanCommitTrace(t, p.prog, c.in, o)
					if !slices.Equal(got, want) || err != nil && want != nil {
						t.Errorf("%s: %s %s/%s: commit points %v (%v), want %v", c.name, p.name, b, u, got, err, want)
					}
				}
				var trace []int
				o.Tune.Commits = &trace
				if _, _, err := commitState(t, prog, c.in, o, false); len(trace) != 0 {
					t.Errorf("%s: %s/%s string parse: commit points %v (%v), want none", c.name, b, u, trace, err)
				}
			}
		}
	}
	for _, op := range []bytecode.FlowOp{bytecode.FlowScanClassCommit, bytecode.FlowScanClassCommitIf} {
		if fused[op] == 0 {
			t.Errorf("no body has %v", op)
		}
	}
}

// TestReaderScanCommitMutants checks that the commit points of TestReaderScanCommitPoints tell a
// wrong chunk and a wrong threshold: with the span of each SCANCLASSCOMMIT one character shorter or
// longer, a scan over chunks commits elsewhere, and with each SCANHOT writing 0 or one more than the
// scan hot span, a hot walk below the threshold commits at its end, or one at the threshold does not.
func TestReaderScanCommitMutants(t *testing.T) {
	t.Parallel()
	mutants := []struct {
		name, src, in string
		patch         func(in *bytecode.FlowInstr)
	}{
		{"span one shorter", scanChunkGrammar, scanCommitCases[0].in, func(in *bytecode.FlowInstr) {
			if x, ok := in.Imm.(bytecode.FlowScanCommitOf); ok {
				x.Span--
				in.Imm = x
			}
		}},
		{"span one longer", scanChunkGrammar, scanCommitCases[0].in, func(in *bytecode.FlowInstr) {
			if x, ok := in.Imm.(bytecode.FlowScanCommitOf); ok {
				x.Span++
				in.Imm = x
			}
		}},
		{"threshold 0", scanHotGrammar, scanHotInput(15), func(in *bytecode.FlowInstr) {
			if in.Op == bytecode.FlowScanHot {
				*in = bytecode.FlowInstr{Op: bytecode.FlowConst, Dst: in.Dst, Imm: 0}
			}
		}},
		{"threshold one more", scanHotGrammar, scanHotInput(16), func(in *bytecode.FlowInstr) {
			if in.Op == bytecode.FlowScanHot {
				*in = bytecode.FlowInstr{Op: bytecode.FlowConst, Dst: in.Dst, Imm: (&state.Tuning{}).ScanHotSpan() + 1}
			}
		}},
	}
	for _, mu := range mutants {
		var want []int
		for _, c := range scanCommitCases {
			if c.src == mu.src && c.in == mu.in {
				want = c.commits
			}
		}
		prog, m := compileReaderCommits(t, mu.src, 1)
		for _, f := range m.Flows {
			if f != nil {
				for i := range f.Code {
					mu.patch(&f.Code[i])
				}
			}
		}
		mutant := New(flowSource{Source: prog.src, m: m})
		for _, b := range []Backend{Bytecode, BytecodeIterative} {
			got, err := scanCommitTrace(t, mutant, mu.in, ParseOptions{Backend: b, Unit: sxirinput.CodePoints})
			if err != nil || slices.Equal(got, want) {
				t.Errorf("%s on %s: commit points %v (%v), as the correct module's", mu.name, b, got, err)
			}
		}
	}
}

// TestReaderScanMemoryIsBounded checks that a reader parse whose committed walk of a hot scan site
// goes over a long run takes memory that does not grow with the run: the walk holds the crossings
// since its last commit point only. The least power of two of memory that a run needs is the same for
// a run 64 times as long.
func TestReaderScanMemoryIsBounded(t *testing.T) {
	t.Parallel()
	if !state.BudgetControlsEnabled {
		t.Skip("budget controls are unavailable in the reference build")
	}
	prog, _ := compileReaderCommits(t, scanHotGrammar, 1)
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		least := func(n int) uint64 {
			in := scanHotInput(n)
			for mem := uint64(1 << 10); mem <= 1<<30; mem *= 2 {
				o := ParseOptions{Backend: b, Unit: sxirinput.CodePoints, Limits: runtime.Limits{Compute: runtime.Unlimited, Memory: mem}}
				if _, _, err := commitState(t, prog, in, o, true); err == nil {
					return mem
				}
			}
			t.Fatalf("%s: a run of %d fits in no limit", b, n)
			return 0
		}
		if short, long := least(1<<14), least(1<<20); long > short {
			t.Errorf("%s: a run of 2^20 characters needs %d bytes, one of 2^14 needs %d", b, long, short)
		}
	}
}
