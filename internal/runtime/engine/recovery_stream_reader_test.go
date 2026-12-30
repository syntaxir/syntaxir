//go:build !sxir_budget_controls_reference

package engine

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// TestStreamRecoveryReaderResumes checks the input of a reader parse of a start rule with a #stream
// repetition whose recovery pass resumes at a commit point: the parse keeps, or reads again and holds,
// no input before that point, so the least memory limit at which it recovers an input that fails late
// is below the length of the input, for a reader without a size too; the mutant whose recovery pass
// starts over holds the whole input. The parse returns what the string parse does, with the lines and
// columns of the positions before the commit point, which an insertion reports for the label of the
// path. The parses that are measured recognize, so that their memory is that of the input.
func TestStreamRecoveryReaderResumes(t *testing.T) {
	t.Parallel()
	const stmt = "\nrule stmt = name \";\" #missing \"\\n\"?\nrule name = [a-z] [0-9]"
	for _, g := range []struct{ name, src string }{
		{"top", "rule main = xs:stmt* #stream $$" + stmt},
		{"path", "rule main = h:\"h\" \"\\n\" w:((xs:stmt* #stream) @error(\"bad list\")) $$" + stmt},
	} {
		prog, _ := compileReaderCommits(t, g.src, 1)
		head := ""
		if g.name == "path" {
			head = "h\n"
		}
		long := head + strings.Repeat("a1;\n", 40000) + "a1\nb2" + strings.Repeat("a1;\n", 4)
		short := []string{head + "a1;\nb2;", head + "a1\nb2;", head + "a1;\na1\nb2", head + "a1;\na1;\na1\n\n", head + "a1;\n?", head, "?"}
		for _, b := range []Backend{Bytecode, BytecodeIterative} {
			for _, u := range []input.PositionUnit{input.Bytes, input.CodePoints} {
				t.Run(g.name+"/"+b.String()+"/"+u.String(), func(t *testing.T) {
					o := ParseOptions{Backend: b, Unit: u, MissingTokens: 8, Expectations: true}
					for _, in := range append(short, long) {
						checkReaderMatchesString(t, prog, in, o)
					}
					o.Recognize = true
					for _, sh := range readerShapes[len(readerShapes)-3:] {
						parse := func(limit uint64, mut int) error {
							o := o
							o.Limits.Memory, o.Tune.PassMut = limit, mut
							_, err := prog.parseShape(sh, long, o)
							return err
						}
						lo, hi := uint64(1), uint64(1<<30)
						for lo < hi {
							if mid := lo + (hi-lo)/2; isSyntaxErrors(parse(mid, 0)) {
								hi = mid
							} else {
								lo = mid + 1
							}
						}
						if hi >= uint64(len(long)) {
							t.Errorf("%s: the recovery needs %d bytes for %d bytes of input", sh.name, hi, len(long))
						}
						if sh.chunks == nil {
							continue // the source is read again
						}
						if err := parse(hi, state.PassNoCheckpoints); !isMemoryStop(err) {
							t.Errorf("%s: the mutant that keeps no checkpoint and so all the input ends with %v at limit %d", sh.name, err, hi)
						}
					}
				})
			}
		}
	}
}

func isMemoryStop(err error) bool {
	le, ok := err.(*runtime.LimitError)
	return ok && le.Kind == runtime.LimitMemory
}
