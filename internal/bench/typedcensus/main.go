//go:build sxir_typedcensus

// Command typedcensus takes the stage-0 censuses of design record 102 on one generated Go parser. It is
// built only by the command bench/typed-census, with the build tag sxir_typedcensus and an overlay
// (go build -overlay) that supplies the parser, generated with observability, as the package gen of this
// directory, and replaces the file hooks.go, whose copy in the tree supplies no parser, with one that
// declares
//
//	func parseValue(string, ...sxirruntime.ParseOption) (any, error) // ParseValue of the parser
//	func built() int // the typed values that the last ParseValue built
//
//	typedcensus INPUT...
//
// For each input it parses with ParseValue twice: once with a rule profile (WithProfile), whose calls
// per rule are the base of the census of boundary crossings, and once without, after which it counts
// the typed values that the parse built (built: the values that the parse took from the chunks of
// struct and node types of its result storage) and those that the result reaches (package
// internal/bench/valuecount). It writes one JSON object: the calls and memo hits per rule, summed over
// the inputs, the values built and reached, and the inputs that ParseValue rejects, which count nothing.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"syntaxir.dev/sxir/internal/bench/valuecount"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

// errNoParser is the failure of a program built without the overlay that supplies its parser.
var errNoParser = errors.New("typedcensus: built without the overlay that supplies the parser (bench/typed-census)")

// ruleCalls are the calls of one rule in the profiles of the inputs.
type ruleCalls struct {
	Entered  int `json:"entered"`
	MemoHits int `json:"memo_hits"`
}

type result struct {
	Rules    map[string]ruleCalls `json:"rules"`
	Built    int64                `json:"built"`
	Reached  int64                `json:"reached"`
	Inputs   int                  `json:"inputs"`
	Rejected int                  `json:"rejected"`
}

func run() error {
	flag.Parse()
	if !hooked {
		return errNoParser
	}
	if flag.NArg() == 0 {
		return fmt.Errorf("no inputs")
	}
	r := result{Rules: map[string]ruleCalls{}}
	for _, path := range flag.Args() {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		in := string(data)
		r.Inputs++
		var prof instrument.Profile
		if _, err := parseValue(in, sxirruntime.WithProfile(&prof)); err != nil {
			r.Rejected++
			continue
		}
		for _, rp := range prof.Snapshot().Rules {
			c := r.Rules[rp.Rule]
			c.Entered += rp.Entered
			c.MemoHits += rp.MemoHits
			r.Rules[rp.Rule] = c
		}
		v, err := parseValue(in)
		if err != nil {
			return fmt.Errorf("%s: ParseValue accepts the input with a profile and rejects it without: %v", path, err)
		}
		r.Built += int64(built())
		r.Reached += int64(valuecount.Count(v))
	}
	return json.NewEncoder(os.Stdout).Encode(r)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "typedcensus:", err)
		os.Exit(1)
	}
}
