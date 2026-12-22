package print_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// foldFailureInputList is codegentest.FoldFailureInputs as the elements of a Go slice literal.
func foldFailureInputList() string {
	var list strings.Builder
	for _, in := range codegentest.FoldFailureInputs {
		fmt.Fprintf(&list, "\t\t%s,\n", strconv.Quote(in))
	}
	return list.String()
}

// TestIgnoreCaseFailureGeneratedGo checks that the generated Go parser agrees with the engine (the closure
// backend, and the stream parser for a stream) where a case-insensitive literal fails after matching a part
// of its text, with and without block units: the accepted spans, the farthest position and the expected sets
// of the errors. The input reaches the stream one byte at a time, so the stream examines the input of the
// failed literal as it demands it.
// TestIgnoreCaseFailureGeneratedTS checks the same output of the generated TypeScript parser.
func TestIgnoreCaseFailureGeneratedGo(t *testing.T) {
	t.Parallel()
	want := enginetest.SpanLines(t, codegentest.FoldFailureGrammar, codegentest.FoldFailureInputs)
	wantStream := enginetest.StreamSpanLines(t, codegentest.FoldFailureStreamGrammar, codegentest.FoldFailureInputs)
	body := "func main() {\n\tfor _, s := range []string{\n" + foldFailureInputList() + "\t} {\n" +
		"\t\tn, err := p.Parse(s)\n\t\tif err != nil {\n\t\t\tfmt.Printf(\"error %s\\n\", err)\n\t\t\tcontinue\n\t\t}\n" +
		"\t\tfmt.Printf(\"ok %d %d\\n\", n.Start(), n.End())\n\t}\n}\n"
	streamBody := "func main() {\n\tfor _, s := range []string{\n" + foldFailureInputList() + "\t} {\n" +
		"\t\tvar spans []string\n" +
		"\t\terr := p.ParseStream(iotest.OneByteReader(strings.NewReader(s)), func(n p.Node) error {\n" +
		"\t\t\tspans = append(spans, fmt.Sprintf(\"%d-%d\", n.Start(), n.End()))\n\t\t\treturn nil\n\t\t})\n" +
		"\t\tfmt.Printf(\"[%s] %v\\n\", strings.Join(spans, \",\"), err)\n\t}\n}\n"
	for _, c := range []struct {
		name string
		opt  map[string]int
	}{{"default", nil}, {"block units", map[string]int{print.BlockUnits: 1}}} {
		t.Run(c.name, func(t *testing.T) {
			codegentest.EachMode(t, func(t *testing.T) {
				runGeneratedProgramWith(t, codegentest.FoldFailureGrammar, common.GenOptions{Package: "p", Start: "main", Opt: c.opt}, body, want)
				runGeneratedProgramWith(t, codegentest.FoldFailureStreamGrammar, common.GenOptions{Package: "p", Start: "main", Stream: true, Opt: c.opt},
					"import (\n\t\"strings\"\n\t\"testing/iotest\"\n)\n\n"+streamBody, wantStream)
			})
		})
	}
}
