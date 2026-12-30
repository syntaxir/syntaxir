package engine

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestCaptureTuple checks the tuple that holds the captures of a rule without an action or an iteration
// whose body is not a sequence: a tuple that the body makes itself, and any other value wrapped in a tuple of one.
func TestCaptureTuple(t *testing.T) {
	t.Parallel()
	for _, tc := range codegentest.CaptureTupleCases() {
		t.Run(tc.Name, func(t *testing.T) {
			program := mustCompile(t, tc.Src)
			for i, input := range tc.Inputs {
				for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
					n, err := program.ParseWith("main", input, ParseOptions{Backend: backend})
					got := ""
					if err == nil {
						got = n.String()
					}
					if got != tc.Want[i] {
						t.Errorf("%s %q: got %s (%v), want %s", backend, input, got, err, tc.Want[i])
					}
				}
			}
		})
	}
}

// TestCaptureTupleRecovered checks that the error of a recovered part of the body is wrapped in a tuple
// of one element, as any value that is not a tuple of the body.
func TestCaptureTupleRecovered(t *testing.T) {
	t.Parallel()
	for _, tc := range codegentest.CaptureTupleRecoveryCases() {
		program := mustCompile(t, tc.Src)
		for _, input := range tc.Inputs {
			baseline := ""
			for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
				n, err := program.ParseWith("main", input, ParseOptions{Backend: backend})
				got := codegentest.ResultJSON(n, err)
				if baseline == "" {
					baseline = got
				}
				if got != baseline {
					t.Errorf("%s: %s %q: %s / %s", tc.Name, backend, input, got, baseline)
				}
				if n.IsValid() && n.Kind() == value.KindError {
					t.Errorf("%s: %s %q: the value is the error itself", tc.Name, backend, input)
				}
				if want := map[string]int{"1-2": 3, "1-2-3": 3, "1-2;": 4, "1": 1, "1+2": 1, "!": 1}[input]; want != 0 && n.IsValid() && n.Len() != want {
					t.Errorf("%s: %s %q: %d elements, want %d: %s", tc.Name, backend, input, n.Len(), want, got)
				}
			}
		}
	}
}

// TestCaptureTupleStream checks that a stream hands over the elements that a parse of the whole input
// puts in its list.
func TestCaptureTupleStream(t *testing.T) {
	t.Parallel()
	for _, tc := range codegentest.CaptureTupleStreamCases() {
		program := mustCompile(t, tc.Src)
		for _, input := range tc.Inputs {
			whole, wholeErr := program.ParseWith("main", input, ParseOptions{Backend: Closure})
			for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
				var got []string
				err := program.ParseStreamWith("main", strings.NewReader(input), func(n value.Node) error {
					got = append(got, n.String())
					return nil
				}, ParseOptions{Backend: backend})
				if (err == nil) != (wholeErr == nil) {
					t.Errorf("%s %q: stream error %v, parse error %v", backend, input, err, wholeErr)
				}
				if err != nil {
					continue
				}
				if want := whole.String(); fmt.Sprintf("([%s])@main", strings.Join(got, " ")) != want {
					t.Errorf("%s %q: stream elements %v, parse %s", backend, input, got, want)
				}
			}
		}
	}
}
