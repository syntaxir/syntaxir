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
//
// With -what allocs it writes, for each API, the objects and bytes that a call allocates on each input
// (Least of package internal/bench/allocs), summed over the inputs, and the number of inputs on which the
// call returns an error. With -what retained it writes the live heap that the values of ParseValue of
// the inputs keep (LiveHeap of package internal/bench/allocs: not the scratch memory that the parser
// keeps in a pool for its next parse), summed over the inputs. The output is one JSON object.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"slices"

	"syntaxir.dev/sxir/internal/bench/allocs"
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
}

func run() error {
	what := flag.String("what", "allocs", "allocs or retained")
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
	default:
		return fmt.Errorf("-what: want allocs or retained, not %q", *what)
	}
	return json.NewEncoder(os.Stdout).Encode(r)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "settingsprobe:", err)
		os.Exit(1)
	}
}
