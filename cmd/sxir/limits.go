package main

// The -max-compute, -max-memory, -max-input and -max-depth flags of the commands that run a parse.

import (
	"flag"
	"fmt"
	"strconv"
	"strings"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime"
)

// limitValue is the value of a limit flag: a decimal number, where 0 selects the default of the
// limit, or the word unlimited, which disables it.
type limitValue uint64

func (v *limitValue) String() string {
	if v == nil {
		return "0"
	}
	if uint64(*v) == runtime.Unlimited {
		return "unlimited"
	}
	return strconv.FormatUint(uint64(*v), 10)
}

func (v *limitValue) Set(s string) error {
	if strings.EqualFold(s, "unlimited") {
		*v = limitValue(runtime.Unlimited)
		return nil
	}
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return fmt.Errorf("want a non-negative integer or unlimited, got %q", s)
	}
	*v = limitValue(n)
	return nil
}

// limitFlags are the flags that bound a parse.
type limitFlags struct {
	compute, memory, maxInput, depth limitValue
}

// register adds the limit flags to fs.
func (l *limitFlags) register(fs *flag.FlagSet) {
	fs.Var(&l.compute, "max-compute", "limit on the cost of the parse: a number of units, 0 for the default of max(2^20, 1024 times the input length), or unlimited")
	fs.Var(&l.memory, "max-memory", "limit on the bytes of storage the parser holds for the parse: a number, 0 for the default of max(2^26, 1024 times the input length), or unlimited")
	fs.Var(&l.maxInput, "max-input", "longest input accepted, in the position unit: a number, or 0 or unlimited for the longest input of any parse, 2^31−1")
	fs.Var(&l.depth, "max-depth", "limit on the nesting of recursive rule calls: a number, 0 for the default (100000), or unlimited (bytecode-iterative only)")
}

// limits returns the limits the flags select.
func (l *limitFlags) limits() runtime.Limits {
	return runtime.Limits{Compute: uint64(l.compute), Memory: uint64(l.memory), Input: uint64(l.maxInput), Depth: uint64(l.depth)}
}

// option returns the parse option that applies the limits.
func (l *limitFlags) option() engine.ParseOption { return engine.WithLimits(l.limits()) }
