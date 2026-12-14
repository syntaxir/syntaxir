//go:build sxir_settingsprobe

// Command settingsprobe measures a generated Go parser for the settings part of bench/metrics
// (docs/performance.md, "Deterministic Metrics"). It is built only by that part, with the build tag
// sxir_settingsprobe and an overlay (go build -overlay) that supplies the parser as the package gen of
// this directory and replaces the file apis.go, whose copy in the tree declares no API, with one that declares
//
//	var apis = map[string]func(string) error{...} // the APIs of the parser, by name
//	func parseValue(string) (any, error)          // ParseValue of the parser
//
// so that one program measures every parser and the size of its binary differs from another's only
// by the parser.
//
//	settingsprobe -what allocs INPUT...    # with GOMAXPROCS=1
//	settingsprobe -what retained INPUT...  # with GOGC=off and GOMAXPROCS=1
//	settingsprobe -what values INPUT...
//	settingsprobe -what repeat -api API -n N INPUT  # under a counter of instructions, with GOGC=off
//
// With -what allocs it writes, for each API, the objects and bytes that a call allocates on each input
// (Least of package internal/bench/allocs), summed over the inputs, and the number of inputs on which the
// call returns an error. With -what retained it writes the live heap that the values of ParseValue of
// the inputs keep (LiveHeap of package internal/bench/allocs: not the scratch memory that the parser
// keeps in a pool for its next parse), summed over the inputs. With -what values it writes the values
// that ParseValue builds for the inputs (Count of package internal/bench/valuecount), summed over the
// inputs, and the number of inputs that it rejects. The output of these is one JSON object.
//
// With -what repeat it calls the API once and then N times more on one input, with the collector off,
// and writes nothing: the probe bench/value-instructions counts the instructions that the process
// retires at two values of N, so that the difference is the work of the calls alone. A call that
// returns an error fails the program, since the probe measures parses that succeed.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"slices"

	"syntaxir.dev/sxir/internal/bench/allocs"
	"syntaxir.dev/sxir/internal/bench/valuecount"
)

// The warm runs and the measurements of a call, as TestMetrics of package bench takes them.
const (
	warmRuns    = 20
	allocRounds = 5
)

// errNoParser is the failure of a program built without the overlay that supplies its parser.
var errNoParser = errors.New("settingsprobe: built without the overlay that supplies the parser (bench/metrics)")

type apiResult struct {
	Objects uint64 `json:"objects"`
	Bytes   uint64 `json:"bytes"`
	Errors  int    `json:"errors"`
}

type result struct {
	APIs            map[string]apiResult `json:"apis,omitempty"`
	RetainedBytes   int64                `json:"retained_bytes"`
	RetainedObjects int64                `json:"retained_objects"`
	Values          int64                `json:"values,omitempty"`
	ValueErrors     int                  `json:"value_errors,omitempty"`
}

func run() error {
	what := flag.String("what", "allocs", "allocs, retained, values or repeat")
	api := flag.String("api", "", "the API that -what repeat calls")
	n := flag.Int("n", 0, "the calls of -what repeat after the first")
	flag.Parse()
	var inputs []string
	for _, path := range flag.Args() {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		inputs = append(inputs, string(data))
	}
	if len(inputs) == 0 {
		return fmt.Errorf("no inputs")
	}
	if len(apis) == 0 {
		return errNoParser
	}
	var r result
	switch *what {
	case "allocs":
		r.APIs = map[string]apiResult{}
		names := make([]string, 0, len(apis))
		for name := range apis {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			call := apis[name]
			var a apiResult
			for _, in := range inputs {
				if call(in) != nil {
					a.Errors++
				}
				o, b := allocs.Least(warmRuns, allocRounds, func() { _ = call(in) })
				a.Objects += o
				a.Bytes += b
			}
			r.APIs[name] = a
		}
	case "retained":
		for _, in := range inputs {
			before := allocs.LiveHeap()
			v, _ := parseValue(in)
			after := allocs.LiveHeap()
			runtime.KeepAlive(v)
			r.RetainedBytes += int64(after.HeapAlloc) - int64(before.HeapAlloc)
			r.RetainedObjects += int64(after.HeapObjects) - int64(before.HeapObjects)
		}
	case "values":
		for _, in := range inputs {
			v, err := parseValue(in)
			if err != nil {
				r.ValueErrors++
				continue
			}
			r.Values += int64(valuecount.Count(v))
		}
	case "repeat":
		return repeat(*api, *n, inputs)
	default:
		return fmt.Errorf("-what: want allocs, retained, values or repeat, not %q", *what)
	}
	return json.NewEncoder(os.Stdout).Encode(r)
}

// repeat calls the API api once and then n times more on the one input of inputs, with the collector
// off from the second call.
func repeat(api string, n int, inputs []string) error {
	call := apis[api]
	if call == nil {
		return fmt.Errorf("-api: the parser has no API %q", api)
	}
	if len(inputs) != 1 || n < 0 {
		return fmt.Errorf("-what repeat takes one input and -n of at least 0, not %d inputs and %d", len(inputs), n)
	}
	in := inputs[0]
	// The first call fills the pools and the tables built on first use, in both processes that the
	// probe subtracts.
	if err := call(in); err != nil {
		return fmt.Errorf("%s: %v", api, err)
	}
	debug.SetGCPercent(-1)
	for range n {
		if err := call(in); err != nil {
			return fmt.Errorf("%s: %v", api, err)
		}
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "settingsprobe:", err)
		os.Exit(1)
	}
}
