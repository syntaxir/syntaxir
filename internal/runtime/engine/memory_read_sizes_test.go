//go:build !sxir_budget_controls_reference

package engine

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"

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
// limit that a parse passes is the same for every read size, on every backend and position unit.
func TestMemoryDecisionIndependentOfReadSizes(t *testing.T) {
	t.Parallel()
	text := codegentest.ReadSizesInput(600)
	stream := mustCompile(t, codegentest.ReadSizesStream)
	whole := mustCompile(t, codegentest.ReadSizesWhole)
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
				}
				for _, k := range kinds {
					var want uint64
					for i, rs := range readSizes {
						got := minMemory(t, func(mem uint64) error { return k.least(rs.reader(text))(mem) })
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
