package mutanttest

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// Tests are the tests of one package that a test runs with go test on mutated sources, for mutants that it builds
// itself instead of through a Batch. A test that fails on the code as it is fails with every mutant too, and so
// proves nothing about any. Check runs the tests on the code as it is, and Mutated, which returns the command of a run
// with a mutant, ends the test if Check has not passed. Both build their command from the same fields, so a mutant
// runs no test, in no package or environment, that was not run without it.
type Tests struct {
	// Dir and Env are the directory and the environment of the go commands, as in exec.Cmd.
	Dir string
	Env []string
	// Pkg is the package, and Names the tests: patterns that each match the whole name of a test.
	Pkg   string
	Names []string
	// Args are further flags of go test. A -timeout among them replaces the limits of Check and Mutated.
	Args []string
	// Overlay is the overlay file of the code as it is, for tests that are not in the sources; Mutated takes one that
	// holds them and the mutant.
	Overlay string
	// CheckedBy names the test of the same package that calls Check, where the test that runs the mutants does not:
	// a test of the long tier for a run too long for the default tier.
	CheckedBy string

	passed bool
}

// mutantTimeout is the limit of a run with one mutant. The default of go test, 10 minutes, is too short: the longest
// runs take 7 to 8 minutes, and a machine can be half as fast as another. A mutant that makes its tests hang costs
// the whole limit, so it stays far below that of the package whose test runs the mutants (150 minutes in the long
// tier): three such mutants leave more than half of that for the other runs.
const mutantTimeout = "20m"

// Check runs the tests on the code as it is, logs how long they take, and ends t if one fails.
func (x *Tests) Check(t testing.TB) {
	t.Helper()
	start := time.Now()
	args := []string{"-timeout=" + baselineTimeout}
	if x.Overlay != "" {
		args = append(args, "-overlay="+x.Overlay)
	}
	if out, err := x.command(args, x.Names).CombinedOutput(); err != nil {
		t.Fatal(baselineError(x.Pkg, x.pattern(x.Names), out, err))
	}
	x.passed = true
	t.Logf("the tests pass without a mutant in %v", time.Since(start).Round(time.Millisecond))
}

// Mutated returns the command that runs the tests with the overlay file of a mutant: those of names, which must be
// among x.Names, or all of them if there are none.
func (x *Tests) Mutated(t testing.TB, overlay string, names ...string) *childexec.Cmd {
	t.Helper()
	if err := x.mutable(names); err != nil {
		t.Fatal(err)
	}
	if len(names) == 0 {
		names = x.Names
	}
	return x.command([]string{"-timeout=" + mutantTimeout, "-overlay=" + overlay}, names)
}

// MutatedIn is Mutated for a mutant in a copy of the module at dir instead of an overlay, which the go command
// ignores in the packages whose coverage it counts.
func (x *Tests) MutatedIn(t testing.TB, dir string) *childexec.Cmd {
	t.Helper()
	if err := x.mutable(nil); err != nil {
		t.Fatal(err)
	}
	cmd := x.command([]string{"-timeout=" + mutantTimeout}, x.Names)
	cmd.Dir = dir
	return cmd
}

// mutable returns why the tests names may not run with a mutant, or nil.
func (x *Tests) mutable(names []string) error {
	if !x.passed && x.CheckedBy == "" {
		return fmt.Errorf("the tests of %s have not passed without a mutant (Tests.Check)", x.Pkg)
	}
	for _, n := range names {
		if !slices.Contains(x.Names, n) {
			return fmt.Errorf("the test %s of %s has not run without a mutant (Tests.Names)", n, x.Pkg)
		}
	}
	return nil
}

func (x *Tests) pattern(names []string) string { return "^(" + strings.Join(names, "|") + ")$" }

// command returns the go test command with args and x.Args, which come last, since go test takes the last value of a
// flag. -vet=off: the verdict reads what the tests report, and vet would only analyze the code again.
func (x *Tests) command(args, names []string) *childexec.Cmd {
	args = slices.Concat([]string{"test", "-count=1", "-vet=off"}, args, x.Args, []string{"-run", x.pattern(names), x.Pkg})
	cmd := childexec.Command("go", args...)
	cmd.Dir, cmd.Env = x.Dir, slices.Clip(x.Env)
	return cmd
}
