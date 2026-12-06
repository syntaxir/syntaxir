package libgo_test

import (
	"fmt"
	"reflect"
	"sync"
	"testing"

	"syntaxir.dev/sxir/internal/bench/inputs"
	csvp "syntaxir.dev/sxir/internal/bench/parsers/csv"
	jsonp "syntaxir.dev/sxir/internal/bench/parsers/json"
	xmlp "syntaxir.dev/sxir/internal/bench/parsers/xml"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// TestTypedParsesConcurrent parses with one typed parser on many goroutines at once, inputs of
// different sizes in turn so that pooled parsers reuse the match cells and chunks of larger and smaller
// parses, and checks every result against a parse of the same input alone. Run it under the race
// detector (go test -race) to check that the scratch a parser keeps for later parses, the match cells
// included, is not shared between parses.
func TestTypedParsesConcurrent(t *testing.T) {
	type parser = func(string, ...sxirruntime.ParseOption) (any, error)
	subjects := []struct {
		name   string
		parse  parser
		inputs []string
	}{
		{"json", wrap(jsonp.ParseValue), []string{inputs.JSONInput(1 << 10), inputs.JSONInput(16 << 10), `[1, "a", {"b": null}]`}},
		{"xml", wrap(xmlp.ParseValue), []string{inputs.XMLInput(1 << 10), inputs.XMLInput(16 << 10)}},
		{"csv", wrap(csvp.ParseValue), []string{inputs.CSVInput(10), inputs.CSVInput(200)}},
	}
	for _, s := range subjects {
		t.Run(s.name, func(t *testing.T) {
			want := make([]any, len(s.inputs))
			for i, in := range s.inputs {
				v, err := s.parse(in)
				if err != nil {
					t.Fatalf("input %d: %v", i, err)
				}
				want[i] = v
			}
			const goroutines, rounds = 8, 6
			var wg sync.WaitGroup
			errs := make(chan error, goroutines*rounds)
			for g := range goroutines {
				wg.Go(func() {
					for r := range rounds {
						i := (g + r) % len(s.inputs)
						v, err := s.parse(s.inputs[i])
						if err != nil {
							errs <- fmt.Errorf("goroutine %d, input %d: %v", g, i, err)
						} else if !reflect.DeepEqual(v, want[i]) {
							errs <- fmt.Errorf("goroutine %d, input %d: the result differs from the parse alone", g, i)
						}
					}
				})
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				t.Error(err)
			}
		})
	}
}

func wrap[T any](f func(string, ...sxirruntime.ParseOption) (T, error)) func(string, ...sxirruntime.ParseOption) (any, error) {
	return func(s string, o ...sxirruntime.ParseOption) (any, error) { return f(s, o...) }
}
