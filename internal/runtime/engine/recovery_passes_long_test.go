//go:build sxir_long && !sxir_budget_controls_reference

package engine_test

import "math"

// The long tier runs the recovery-pass differentials over every grammar of testdata/grammars.
func init() { corpusGrammars = math.MaxInt }
