package enginetest

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// NestingRuns compiles the grammar of c with the settings s and parses and recognizes every input of
// c under each of its depth limits on the backend b, with expectations, under the default compute
// limit if controlled and without one otherwise. It returns one line for each, in the order and the
// form of the lines of codegentest.GeneratedNestingRuns, so that the engine and the generated parsers
// compare line for line: a controlled parse ends its line with the units it counted, and one without
// limit controls with "units=-", as a generated parser without them does.
func NestingRuns(t *testing.T, c codegentest.NestingCase, s pass.Settings, b engine.Backend, controlled bool) string {
	t.Helper()
	g, err := compiletest.Parse(c.Src)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := entry.Compile(g, entry.Options{Settings: s})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, limit := range c.Limits {
		for _, in := range c.Inputs(limit) {
			for _, recognize := range []bool{false, true} {
				var used sxirruntime.ComputeReport
				o := engine.ParseOptions{Backend: b, Expectations: true, Recognize: recognize,
					Limits: sxirruntime.Limits{Depth: uint64(limit), Compute: sxirruntime.Unlimited}}
				units := "-"
				if controlled {
					o.Limits.Compute, o.ComputeReport = 0, &used
				}
				n, err := prog.ParseWith("", in, o)
				if controlled {
					units = fmt.Sprint(used.Units)
				}
				fmt.Fprintf(&out, "%d %q recognize=%t: %s units=%s\n", limit, in, recognize, codegentest.ResultJSON(n, err), units)
			}
		}
	}
	return out.String()
}
