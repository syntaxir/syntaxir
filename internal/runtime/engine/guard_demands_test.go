package engine

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/checked"
	checkpkg "syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// errInjected is the error of a reader that fails at an offset.
var errInjected = errors.New("injected read error")

// failingReader yields s in reads of at most chunk bytes (all of it where chunk is 0), and fails with
// errInjected once it has yielded failAt bytes, if failAt is not negative; it ends with io.EOF.
type failingReader struct {
	s             string
	chunk, failAt int
	read          int
}

func (r *failingReader) Read(b []byte) (int, error) {
	if r.failAt >= 0 && r.read >= r.failAt {
		return 0, errInjected
	}
	rest := r.s[r.read:]
	if r.failAt >= 0 {
		rest = r.s[r.read:r.failAt]
	}
	if rest == "" {
		return 0, io.EOF
	}
	if r.chunk > 0 && len(rest) > r.chunk {
		rest = rest[:r.chunk]
	}
	n := copy(b, rest)
	r.read += n
	return n, nil
}

// compileGuards compiles src with the default settings, or with the guards and the guards through
// trivia off: the plain evaluation, which skips no alternative.
func compileGuards(t *testing.T, src string, plain bool) *Program {
	t.Helper()
	g, err := parseTest(src)
	if err != nil {
		t.Fatalf("syntax error: %v\n%s", err, src)
	}
	var s pass.Settings
	if plain {
		for _, name := range []string{corepass.PassGuards, corepass.PassTriviaGuards} {
			if s, err = s.With(name, 0); err != nil {
				t.Fatal(err)
			}
		}
	}
	c, err := checked.Compile(g, checked.Options{Settings: s, Compile: checkpkg.Options{SourceInfo: true}}, nil)
	if err != nil {
		t.Fatalf("compile error: %v\n%s", err, src)
	}
	return New(c)
}

// demandOutcome describes the outcome of a reader or stream parse: the elements of a stream, the
// error, with the limit, the units used and requested of an interruption, and the compute units.
func demandOutcome(err error, units uint64, elements []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "elements %v units %d", elements, units)
	var limit *runtime.LimitError
	switch {
	case errors.As(err, &limit):
		fmt.Fprintf(&b, " interrupted: %v limit %d, used %d, requested %d", limit.Kind, limit.Limit, limit.Used, limit.Requested)
	case err != nil:
		fmt.Fprintf(&b, " error %v", err)
	}
	return b.String()
}

// demandRun is one parse of a guard-demand check: the input limit (0 for none), the size of the reads
// (0 for the whole input at once) and the offset at which the reader fails (negative for none).
type demandRun struct{ limit, chunk, failAt int }

// demandRuns are the runs of an input of n bytes: every input limit from 1 to n+1 read whole and a byte
// at a time, every size of the reads without a limit, and a read error at every offset, read whole and
// a byte at a time, with and without an input limit that a demand there reaches.
func demandRuns(n int) []demandRun {
	runs := []demandRun{{0, 0, -1}}
	for l := 1; l <= n+1; l++ {
		runs = append(runs, demandRun{l, 0, -1}, demandRun{l, 1, -1})
	}
	for c := 1; c < n; c++ {
		runs = append(runs, demandRun{0, c, -1})
	}
	for k := 0; k <= n; k++ {
		runs = append(runs, demandRun{0, 0, k}, demandRun{0, 1, k}, demandRun{k + 1, 1, k})
	}
	return runs
}

// parseDemand parses in with the run d as a stream, or as a reader parse of the whole input.
func parseDemand(prog *Program, in string, d demandRun, stream bool, o ParseOptions) string {
	var units uint64
	o.Expectations, o.ComputeReport = true, &units
	o.Limits.Input = uint64(d.limit)
	r := &failingReader{s: in, chunk: d.chunk, failAt: d.failAt}
	if !stream {
		n, err := prog.ParseReaderWith("main", r, o)
		return fmt.Sprintf("%s %s", demandOutcome(err, units, nil), codegentest.ResultJSON(n, err))
	}
	var elements []string
	err := prog.ParseStreamWith("main", r, func(n value.Node) error {
		elements = append(elements, codegentest.ResultJSON(n, nil))
		return nil
	}, o)
	return demandOutcome(err, units, elements)
}

// TestGuardDemandsMatchEvaluation checks that the guards of the engines demand input where the
// evaluation of the alternatives they skip demands it (spec/flow-ir/lowering.md#guards): over the
// guard-demand cases and the stream corpus, every reader parse and stream of the closure engine and
// both VMs, in both position units, with every input limit, every size of reads and a read error at
// every offset, gives the outcome, the interruption with its units used and requested, and the
// compute units of the same parse with the guards and the guards through trivia off. The generated
// parsers are compared with the engine on the same cases (TestGeneratedStreamGuardDemands,
// TestStreamOracleGuardDemands).
func TestGuardDemandsMatchEvaluation(t *testing.T) {
	t.Parallel()
	cases := append(codegentest.GuardDemandCases(), codegentest.StreamCorpus...)
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			guarded, plain := compileGuards(t, c.Src, false), compileGuards(t, c.Src, true)
			for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
				for _, u := range []input.PositionUnit{input.Bytes, input.CodePoints} {
					o := ParseOptions{Backend: b, Unit: u}
					for _, in := range c.Inputs {
						if len(in) > 24 {
							continue
						}
						for _, d := range demandRuns(len(in)) {
							for _, stream := range []bool{true, false} {
								want, got := parseDemand(plain, in, d, stream, o), parseDemand(guarded, in, d, stream, o)
								if got != want {
									t.Errorf("%v %v %q limit %d, reads of %d, failing at %d, stream %t: guards change the parse\n guards    %s\n no guards %s", b, u, in, d.limit, d.chunk, d.failAt, stream, got, want)
								}
							}
						}
					}
				}
			}
		})
	}
}
