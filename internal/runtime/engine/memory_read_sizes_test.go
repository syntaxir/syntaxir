//go:build !sxir_budget_controls_reference

package engine

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// atMostReader returns at most size bytes per Read.
type atMostReader struct {
	r    io.Reader
	size int
}

func (c atMostReader) Read(b []byte) (int, error) { return c.r.Read(b[:min(len(b), c.size)]) }

// readSizes are the ways the tests deliver an input: a byte, a few odd sizes and the whole input
// per read.
var readSizes = []struct {
	name   string
	reader func(string) io.Reader
}{
	{"one-byte", func(s string) io.Reader { return iotest.OneByteReader(strings.NewReader(s)) }},
	{"2", func(s string) io.Reader { return atMostReader{strings.NewReader(s), 2} }},
	{"3", func(s string) io.Reader { return atMostReader{strings.NewReader(s), 3} }},
	{"7", func(s string) io.Reader { return atMostReader{strings.NewReader(s), 7} }},
	{"64", func(s string) io.Reader { return atMostReader{strings.NewReader(s), 64} }},
	{"1000", func(s string) io.Reader { return atMostReader{strings.NewReader(s), 1000} }},
	{"whole", func(s string) io.Reader { return strings.NewReader(s) }},
}

// The memory count of a stream and of a reader parse follows the window up to the furthest position
// the parse demanded, and the buffer is compacted by that window, so the decision of a Memory limit
// does not depend on how much each read delivers (spec/runtime/parsing.md, Memory Limit): the least
// limit that a parse passes is the same for every read size, on every backend and position unit. A
// reader parse with commit points counts its held anchors too, and reads observe no memory count.
func TestMemoryDecisionIndependentOfReadSizes(t *testing.T) {
	t.Parallel()
	text := codegentest.ReadSizesInput(600)
	stream := mustCompile(t, codegentest.ReadSizesStream)
	whole := mustCompile(t, codegentest.ReadSizesWhole)
	commits, _ := compileReaderCommits(t, readSizesCommits, 1)
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, u := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
			t.Run(fmt.Sprintf("%s/%s", b, u), func(t *testing.T) {
				t.Parallel()
				opts := func(mem uint64) ParseOptions {
					return ParseOptions{Backend: b, Unit: u, Limits: runtime.Limits{Compute: runtime.Unlimited, Memory: mem}}
				}
				kinds := []struct {
					name  string
					least func(io.Reader) func(uint64) error
				}{
					{"stream", func(r io.Reader) func(uint64) error {
						return func(mem uint64) error {
							return stream.ParseStreamWith("main", r, func(value.Node) error { return nil }, opts(mem))
						}
					}},
					{"reader", func(r io.Reader) func(uint64) error {
						return func(mem uint64) error {
							_, err := whole.ParseReaderWith("main", r, opts(mem))
							return err
						}
					}},
					{"reader with commit points", func(r io.Reader) func(uint64) error {
						return func(mem uint64) error {
							_, err := commits.ParseReaderWith("main", r, opts(mem))
							return err
						}
					}},
				}
				for _, k := range kinds {
					in := text
					if k.name == "reader with commit points" {
						in = readSizesCommitsInput
					}
					var want uint64
					for i, rs := range readSizes {
						got := minMemory(t, func(mem uint64) error { return k.least(rs.reader(in))(mem) })
						if i == 0 {
							want = got
						} else if got != want {
							t.Errorf("%s: least memory with reads of %s is %d, with one-byte reads %d", k.name, rs.name, got, want)
						}
					}
				}
			})
		}
	}
}

// readSizesCommits is a reader grammar with commit points at two levels whose elements build no
// value, so that its count follows its window and its anchors rather than a result that grows with
// the input: the choice of group holds an anchor, which keeps a character for the later
// alternatives, while the commit points of the leaves inside a group pass it.
const readSizesCommits = `rule main = (-group)*
rule group = "(" (-leaf)* ")"? / "[" "]" / leaf
rule leaf = [a-zé] [a-zé]* "\n"`

// readSizesCommitsInput is the input of readSizesCommits: groups of 30 leaves, with keys of ASCII
// letters and of é, and bare leaves between them, and in the middle a leaf long enough that its
// window, which no commit point passes, is the most that the parse counts.
var readSizesCommitsInput = func() string {
	var b strings.Builder
	for i := range 200 {
		if i%3 != 0 {
			b.WriteString("(")
		}
		for j := range 30 {
			key := strings.Repeat(string(rune('a'+(i+j)%26)), 1+j%3)
			if (i+j)%4 == 1 {
				key += "é"
			}
			fmt.Fprintf(&b, "%s\n", key)
		}
		if i%3 == 1 {
			b.WriteString(")")
		}
		if i == 100 {
			fmt.Fprintf(&b, "%s\n", strings.Repeat("z", 20000))
		}
	}
	return b.String()
}()

// TestMemoryDecisionReadSizeMutants is the negative control of TestMemoryDecisionIndependentOfReadSizes
// for a reader parse with commit points: a count that includes what the reads delivered past the
// window (MemoryCountsReadAhead), or a read that observes the memory count (MemoryObservesReads),
// makes the least limit that the parse passes depend on the read sizes, and the read sizes of the
// test show it. A count that leaves out the held anchors (MemoryLeavesOutAnchors) passes less.
func TestMemoryDecisionReadSizeMutants(t *testing.T) {
	t.Parallel()
	prog, _ := compileReaderCommits(t, readSizesCommits, 1)
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		for _, u := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
			t.Run(fmt.Sprintf("%s/%s", b, u), func(t *testing.T) {
				t.Parallel()
				least := func(mut int, rs func(string) io.Reader) uint64 {
					var commits []int
					return minMemory(t, func(mem uint64) error {
						o := ParseOptions{Backend: b, Unit: u, Limits: runtime.Limits{Compute: runtime.Unlimited, Memory: mem}}
						o.Tune.MemoryMut = mut
						commits = commits[:0]
						o.Tune.Commits = &commits
						_, err := prog.ParseReaderWith("main", rs(readSizesCommitsInput), o)
						if err == nil && len(commits) < 1000 {
							t.Fatalf("%d commit points, want one per leaf", len(commits))
						}
						return err
					})
				}
				for _, mut := range []int{state.MemoryCountsReadAhead, state.MemoryObservesReads} {
					first := least(mut, readSizes[0].reader)
					differs := false
					for _, rs := range readSizes[1:] {
						differs = differs || least(mut, rs.reader) != first
					}
					if !differs {
						t.Errorf("mutant %d: the least memory is %d for every read size", mut, first)
					}
				}
				whole := readSizes[len(readSizes)-1].reader
				if with, without := least(0, whole), least(state.MemoryLeavesOutAnchors, whole); without >= with {
					t.Errorf("the least memory without the anchors is %d, with them %d", without, with)
				}
			})
		}
	}
}

// errReaderEnd is the error of a reader of TestMemoryDecisionAtReaderEnds, and the value of its panic.
var errReaderEnd = errors.New("the reader fails")

// endingReader yields the input of r and then an error, or a panic if panics is set. With held set the
// error comes with the last bytes, so that the buffer of the parse may hold it before its demand.
type endingReader struct {
	r            io.Reader
	left         int
	panics, held bool
}

func (e *endingReader) Read(b []byte) (int, error) {
	if e.left == 0 {
		if e.panics {
			panic(errReaderEnd)
		}
		return 0, errReaderEnd
	}
	n, err := e.r.Read(b)
	e.left -= n
	if err == nil && e.left == 0 && e.held {
		err = errReaderEnd
	}
	return n, err
}

// TestMemoryDecisionAtReaderEnds checks the check before the demand that ends a parse by an error or a
// panic of the reader or by the Input limit (spec/runtime/parsing.md, Checks and Interruptions): it
// observes the memory count, however few units the parse has counted since the last observation, so the
// least Memory under which the parse ends with the error, the panic or the Input limit is the same for
// every read size. A parse without that check (MemorySkipsDemandChecks) ends so under a smaller Memory.
func TestMemoryDecisionAtReaderEnds(t *testing.T) {
	t.Parallel()
	text := codegentest.ReadSizesInput(600)
	stream := mustCompile(t, codegentest.ReadSizesStream)
	whole := mustCompile(t, codegentest.ReadSizesWhole)
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, u := range []sxirinput.PositionUnit{sxirinput.Bytes, sxirinput.CodePoints} {
			for _, end := range []string{"error", "error with data", "panic", "Input"} {
				t.Run(fmt.Sprintf("%s/%s/%s", b, u, end), func(t *testing.T) {
					t.Parallel()
					// parse returns nil if the parse of the kind ends as end says under the limit mem.
					parse := func(kind string, rs func(string) io.Reader, mut int, mem uint64) (err error) {
						o := ParseOptions{Backend: b, Unit: u, Limits: runtime.Limits{Compute: runtime.Unlimited, Memory: mem}}
						o.Tune.MemoryMut = mut
						n := len(text)
						var r io.Reader = &endingReader{r: rs(text), left: n, panics: end == "panic", held: end == "error with data"}
						if end == "Input" {
							if u == sxirinput.CodePoints {
								n = len([]rune(text))
							}
							r, o.Limits.Input = rs(text), uint64(n-1)
						}
						defer func() {
							x := recover()
							if x != nil && x != errReaderEnd {
								panic(x)
							}
							var le *runtime.LimitError
							switch {
							case x != nil && end == "panic", errors.Is(err, errReaderEnd) && end != "panic" && end != "Input":
								err = nil
							case errors.As(err, &le) && le.Kind == runtime.LimitInput && end == "Input":
								err = nil
							case le == nil || le.Kind != runtime.LimitMemory:
								t.Fatalf("%s ends with %v, %v", kind, err, x)
							}
						}()
						if kind == "stream" {
							return stream.ParseStreamWith("main", r, func(value.Node) error { return nil }, o)
						}
						_, err = whole.ParseReaderWith("main", r, o)
						return err
					}
					for _, kind := range []string{"stream", "reader"} {
						var want uint64
						for i, rs := range readSizes {
							got := minMemory(t, func(mem uint64) error { return parse(kind, rs.reader, 0, mem) })
							if i == 0 {
								want = got
							} else if got != want {
								t.Errorf("%s: least memory with reads of %s is %d, with one-byte reads %d", kind, rs.name, got, want)
							}
						}
						// The count of a reader parse grows to its end, so its last check decides.
						if kind == "reader" {
							one := readSizes[0].reader
							if got := minMemory(t, func(mem uint64) error { return parse(kind, one, state.MemorySkipsDemandChecks, mem) }); got >= want {
								t.Errorf("the least memory without the check at the end is %d, with it %d", got, want)
							}
						}
					}
				})
			}
		}
	}
}
