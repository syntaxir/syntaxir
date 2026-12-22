package enginetest

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// SpanLines parses each input from main on the closure backend and returns a line for each: "ok START END"
// with the span of the result, or "error MESSAGE". The tests of the generators print the same lines from a
// generated parser.
func SpanLines(t testing.TB, src string, inputs []string) string {
	t.Helper()
	prog := MustCompile(t, src)
	var b strings.Builder
	for _, in := range inputs {
		n, err := prog.ParseWith("main", in, engine.ParseOptions{Expectations: true, Backend: engine.Closure})
		if err != nil {
			fmt.Fprintf(&b, "error %s\n", err)
			continue
		}
		fmt.Fprintf(&b, "ok %d %d\n", n.Start(), n.End())
	}
	return b.String()
}

// StreamSpanLines is SpanLines for the stream of a grammar with #stream: a line "[S-E,...] ERROR" for each
// input with the spans of the elements in order and the error, or <nil>. The engine parses a stream with its
// stream parser whatever the backend; the closure backend, as in SpanLines, sets its descriptions and depth.
func StreamSpanLines(t testing.TB, src string, inputs []string) string {
	t.Helper()
	prog := MustCompile(t, src)
	var b strings.Builder
	for _, in := range inputs {
		var spans []string
		err := prog.ParseStreamWith("main", strings.NewReader(in), func(n value.Node) error {
			spans = append(spans, fmt.Sprintf("%d-%d", n.Start(), n.End()))
			return nil
		}, engine.ParseOptions{Expectations: true, Backend: engine.Closure})
		fmt.Fprintf(&b, "[%s] %v\n", strings.Join(spans, ","), err)
	}
	return b.String()
}
