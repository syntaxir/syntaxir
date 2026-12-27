package main

// The -missing-tokens and -no-recovery flags of the commands that run a parse.

import (
	"flag"
	"fmt"
	"strconv"

	"syntaxir.dev/sxir/internal/runtime/engine"
)

// tokenLimit is the value of -missing-tokens: a non-negative number of insertions.
type tokenLimit int

func (v *tokenLimit) String() string {
	if v == nil {
		return "0"
	}
	return strconv.Itoa(int(*v))
}

func (v *tokenLimit) Set(s string) error {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return fmt.Errorf("want a non-negative integer, got %q", s)
	}
	*v = tokenLimit(n)
	return nil
}

// recoveryFlags are the flags that choose how a parse recovers.
type recoveryFlags struct {
	missingTokens tokenLimit
	noRecovery    bool
}

// register adds the recovery flags to fs.
func (r *recoveryFlags) register(fs *flag.FlagSet) {
	fs.Var(&r.missingTokens, "missing-tokens", "insert up to this many missing #missing literals in an invalid input (0 inserts nothing)")
	fs.BoolVar(&r.noRecovery, "no-recovery", false, "parse with recovery off: #recover and #missing do nothing, whatever -missing-tokens says")
}

// options returns the parse options of the flags. The runtime gives WithoutRecovery precedence over
// WithMissingTokens, whatever their order.
func (r *recoveryFlags) options() []engine.ParseOption {
	opts := []engine.ParseOption{engine.WithMissingTokens(int(r.missingTokens))}
	if r.noRecovery {
		opts = append(opts, engine.WithoutRecovery())
	}
	return opts
}
