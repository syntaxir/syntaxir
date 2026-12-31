package mutanttest

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const schemaLib = `package lib

import "strings"

// Sum adds its arguments.
func Sum(xs ...int) int {
	s := 0
	for _, x := range xs {
		s += x
	}
	return s
}

type Box[T any] struct{ v T }

func (b *Box[T]) Get() T { return b.v }

func Max[T int | float64](a, b T) T {
	if a > b {
		return a
	}
	return b
}

var calls int

func touch(n int) {
	calls += n
}

func Upper(s string) string { touch(1); return strings.ToUpper(s) }

func Unnamed(int) int { return 1 }

const Limit = 3
`

const schemaLibTest = `package lib

import "testing"

func TestSum(t *testing.T) {
	if Sum(1, 2, 3) != 6 {
		t.Fatal("Sum")
	}
}

func TestBox(t *testing.T) {
	b := &Box[string]{"x"}
	if b.Get() != "x" {
		t.Fatal("Get")
	}
}

func TestMax(t *testing.T) {
	if Max(1, 2) != 2 || Max(2.5, 1.5) != 2.5 {
		t.Fatal("Max")
	}
}

func TestUpper(t *testing.T) {
	calls = 0
	if Upper("a") != "A" || calls != 1 {
		t.Fatal("Upper")
	}
}

func TestUnnamed(t *testing.T) {
	if Unnamed(0) != 1 || Limit != 3 {
		t.Fatal("Unnamed")
	}
}
`

// TestBatch runs mutants of a scratch package through a Batch: the mutants of function bodies, of generic and
// variadic functions and of methods run from one schema build, the others (a change of a constant, of a function
// whose parameter has no name) one by one; every mutant that breaks a test is reported with its failure, and a
// mutant that changes nothing passes, either way.
func TestBatch(t *testing.T) {
	dir := scratchDir(t)
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/lib\n\ngo 1.24\n")
	write("lib.go", schemaLib)
	write("lib_test.go", schemaLibTest)
	path := filepath.Join(dir, "lib.go")
	mutate := func(old, new string) map[string]string {
		if strings.Count(schemaLib, old) != 1 {
			t.Fatalf("lib.go has no single %q", old)
		}
		return map[string]string{path: strings.Replace(schemaLib, old, new, 1)}
	}
	env := append(os.Environ(), "GOFLAGS=", "GOWORK=off")
	cases := []struct {
		name   string
		m      Mutant
		schema bool
		killed string // the test that must fail, or "" for a mutant that must survive
	}{
		{"a variadic sum skips an element", Mutant{Replace: mutate("s += x", "s += x * 0"), Pkgs: []string{"."}, Run: "^TestSum$"}, true, "TestSum"},
		{"a generic method returns the zero", Mutant{Replace: mutate("return b.v", "var z T; return z"), Pkgs: []string{"."}, Run: "^TestBox$"}, true, "TestBox"},
		{"a generic function takes the least", Mutant{Replace: mutate("if a > b {", "if a < b {"), Pkgs: []string{"."}, Run: "^TestMax$"}, true, "TestMax"},
		{"a callee counts twice", Mutant{Replace: mutate("calls += n", "calls += 2 * n"), Pkgs: []string{"."}, Run: "^TestUpper$"}, true, "TestUpper"},
		{"an equivalent sum", Mutant{Replace: mutate("s := 0", "s := 0 * 1"), Pkgs: []string{"."}, Run: "^TestSum$"}, true, ""},
		{"a constant changes", Mutant{Replace: mutate("const Limit = 3", "const Limit = 4"), Pkgs: []string{"."}, Run: "^TestUnnamed$"}, false, "TestUnnamed"},
		{"a function with an unnamed parameter", Mutant{Replace: mutate("return 1 }", "return 2 }"), Pkgs: []string{"."}, Run: "^TestUnnamed$"}, false, "TestUnnamed"},
	}
	var ms []Mutant
	for _, c := range cases {
		ms = append(ms, c.m)
	}
	b := NewBatch(t, dir, env, nil, ms)
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if b.Schema(i) != c.schema {
				t.Errorf("Schema = %v, want %v", b.Schema(i), c.schema)
			}
			out, err := b.Test(i)
			switch {
			case c.killed == "" && err != nil:
				t.Errorf("the mutant that changes nothing fails: %v\n%s", err, out)
			case c.killed != "" && (err == nil || !strings.Contains(string(out), "--- FAIL: "+c.killed)):
				t.Errorf("the mutant is not reported killed by %s: %v\n%s", c.killed, err, out)
			}
		})
	}
}

// fatalTB is a testing.TB that keeps the message of a Fatal and ends the goroutine that calls it.
type fatalTB struct {
	testing.TB
	msg string
}

func (f *fatalTB) Fatal(args ...any) {
	f.msg = fmt.Sprint(args...)
	runtime.Goexit()
}

// TestBatchFailsWhenATestFailsWithoutAMutant gives a Batch a test that fails on the code as it is, which every
// mutant would seem to break: NewBatch must fail and name the test, whether the mutant runs from the schema or by
// itself, and among tests that pass. Without that test the batch goes on.
func TestBatchFailsWhenATestFailsWithoutAMutant(t *testing.T) {
	t.Parallel()
	dir := scratchDir(t)
	broken := schemaLibTest + "\nfunc TestBroken(t *testing.T) { t.Fatal(\"broken\", Sum(), Limit) }\n"
	for name, text := range map[string]string{"go.mod": "module example.com/lib\n\ngo 1.24\n", "lib.go": schemaLib, "lib_test.go": broken} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mutate := func(old, new string) map[string]string {
		return map[string]string{filepath.Join(dir, "lib.go"): strings.Replace(schemaLib, old, new, 1)}
	}
	env := append(os.Environ(), "GOFLAGS=", "GOWORK=off")
	body, constant := mutate("s += x", "s += x * 0"), mutate("const Limit = 3", "const Limit = 4")
	for _, c := range []struct {
		name    string
		mutants []Mutant
		schema  bool
		fails   bool
	}{
		{"schema", []Mutant{{Replace: body, Pkgs: []string{"."}, Run: "^TestSum$"}, {Replace: body, Pkgs: []string{"."}, Run: "^TestBroken$"}}, true, true},
		{"one by one", []Mutant{{Replace: constant, Pkgs: []string{"."}, Run: "^TestUnnamed$"}, {Replace: constant, Pkgs: []string{"."}, Run: "^TestBroken$"}}, false, true},
		{"every test", []Mutant{{Replace: body, Pkgs: []string{"."}, Run: "^TestSum$"}, {Replace: body, Pkgs: []string{"."}}}, true, true},
		{"passing tests", []Mutant{{Replace: body, Pkgs: []string{"."}, Run: "^TestSum$"}, {Replace: constant, Pkgs: []string{"."}, Run: "^TestUnnamed$"}}, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			tb := &fatalTB{TB: t}
			var b *Batch
			done := make(chan struct{})
			go func() {
				defer close(done)
				b = NewBatch(tb, dir, env, nil, c.mutants)
			}()
			<-done
			if !c.fails {
				if b == nil {
					t.Fatalf("NewBatch fails: %s", tb.msg)
				}
				if b.Schema(0) != c.schema {
					t.Errorf("Schema = %v, want %v", b.Schema(0), c.schema)
				}
				return
			}
			if b != nil {
				t.Fatal("NewBatch goes on with a test that fails without a mutant")
			}
			for _, want := range []string{"the test fails without a mutant", "--- FAIL: TestBroken"} {
				if !strings.Contains(tb.msg, want) {
					t.Errorf("the failure has no %q:\n%s", want, tb.msg)
				}
			}
			if strings.Contains(tb.msg, "--- FAIL: TestSum") {
				t.Errorf("a test that passes is reported:\n%s", tb.msg)
			}
		})
	}
}

// TestTests checks that Tests.Check ends the test whose mutants run a test that fails without them, with the output of
// that test, and goes on after tests that pass; and that Tests.Mutated runs the tests with a mutant only after that, and
// only those that ran without it.
func TestTests(t *testing.T) {
	t.Parallel()
	dir := scratchDir(t)
	broken := schemaLibTest + "\nfunc TestBroken(t *testing.T) { t.Fatal(\"broken\") }\n"
	for name, text := range map[string]string{"go.mod": "module example.com/lib\n\ngo 1.24\n", "lib.go": schemaLib, "lib_test.go": broken,
		"mutant.go": strings.Replace(schemaLib, "s += x", "s -= x", 1)} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The mutant is no file of the package, only the replacement of one.
	mutant := filepath.Join(dir, "mutant.txt")
	if err := os.Rename(filepath.Join(dir, "mutant.go"), mutant); err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(dir, "overlay.json")
	if err := writeOverlay(overlay, map[string]string{filepath.Join(dir, "lib.go"): mutant}); err != nil {
		t.Fatal(err)
	}
	// ends reports whether f ends the test that it is given, and with what message.
	ends := func(f func(testing.TB)) (bool, string) {
		tb, passed := &fatalTB{TB: t}, false
		done := make(chan struct{})
		go func() {
			defer close(done)
			f(tb)
			passed = true
		}()
		<-done
		return !passed, tb.msg
	}
	tests := func(names ...string) *Tests {
		return &Tests{Dir: dir, Env: append(os.Environ(), "GOFLAGS=", "GOWORK=off"), Pkg: ".", Names: names}
	}
	x := tests("TestSum", "TestBroken")
	if end, msg := ends(x.Check); !end || !strings.Contains(msg, "the test fails without a mutant") || !strings.Contains(msg, "--- FAIL: TestBroken") {
		t.Errorf("a test that fails without a mutant: ends = %v\n%s", end, msg)
	}
	if end, _ := ends(func(tb testing.TB) { x.Mutated(tb, overlay) }); !end {
		t.Error("tests that failed without a mutant run with one")
	}
	x = tests("TestSum", "TestMax")
	if end, _ := ends(func(tb testing.TB) { x.Mutated(tb, overlay) }); !end {
		t.Error("tests that did not run without a mutant run with one")
	}
	if end, _ := ends(func(tb testing.TB) { x.MutatedIn(tb, dir) }); !end {
		t.Error("tests that did not run without a mutant run in a copy with one")
	}
	if end, msg := ends(x.Check); end {
		t.Fatalf("tests that pass end the test:\n%s", msg)
	}
	if end, _ := ends(func(tb testing.TB) { x.Mutated(tb, overlay, "TestBroken") }); !end {
		t.Error("a test that is not in Names runs with a mutant")
	}
	if out, err := x.Mutated(t, overlay).CombinedOutput(); err == nil || !strings.Contains(string(out), "--- FAIL: TestSum") {
		t.Errorf("the mutant passes its test: %v\n%s", err, out)
	}
	if out, err := x.Mutated(t, overlay, "TestMax").CombinedOutput(); err != nil {
		t.Errorf("the mutant fails the test of other code: %v\n%s", err, out)
	}
	// The go command ignores an overlay in a package whose coverage it counts, but not a copy with the mutant.
	copied := t.TempDir()
	for name, text := range map[string]string{"go.mod": "module example.com/lib\n\ngo 1.24\n", "lib_test.go": broken,
		"lib.go": strings.Replace(schemaLib, "s += x", "s -= x", 1)} {
		if err := os.WriteFile(filepath.Join(copied, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	x.Args = []string{"-covermode=count"}
	if out, err := x.MutatedIn(t, copied).CombinedOutput(); err == nil || !strings.Contains(string(out), "--- FAIL: TestSum") {
		t.Errorf("the mutant in a copy passes its test: %v\n%s", err, out)
	}
	x = tests("TestSum")
	x.CheckedBy = "TestElsewhere"
	if end, msg := ends(func(tb testing.TB) { x.Mutated(tb, overlay) }); end {
		t.Errorf("tests that another test checks do not run with a mutant:\n%s", msg)
	}
	// go test takes the last -timeout: that of the run with a mutant, or the one in Args.
	for _, args := range [][]string{nil, {"-timeout=1h"}} {
		x.Args = args
		var limits []string
		for _, a := range x.Mutated(t, overlay).Args {
			if strings.HasPrefix(a, "-timeout=") {
				limits = append(limits, a)
			}
		}
		if want := append([]string{"-timeout=" + mutantTimeout}, args...); !slices.Equal(limits, want) {
			t.Errorf("Args %q: the limits of the run with a mutant are %q, want %q", args, limits, want)
		}
	}
}

// TestBatchFallsBackWhenTheSchemaDoesNotBuild gives a Batch a mutant that does not compile: the schema build fails,
// so every mutant runs one by one, the broken one fails to build and the other is still killed.
func TestBatchFallsBackWhenTheSchemaDoesNotBuild(t *testing.T) {
	dir := scratchDir(t)
	for name, text := range map[string]string{"go.mod": "module example.com/lib\n\ngo 1.24\n", "lib.go": schemaLib, "lib_test.go": schemaLibTest} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "lib.go")
	env := append(os.Environ(), "GOFLAGS=", "GOWORK=off")
	b := NewBatch(t, dir, env, nil, []Mutant{
		{Replace: map[string]string{path: strings.Replace(schemaLib, "s += x", "s += y", 1)}, Pkgs: []string{"."}, Run: "^TestSum$"},
		{Replace: map[string]string{path: strings.Replace(schemaLib, "if a > b {", "if a < b {", 1)}, Pkgs: []string{"."}, Run: "^TestMax$"},
	})
	if b.Schema(0) || b.Schema(1) {
		t.Fatalf("a schema that does not build runs mutants: %v %v", b.Schema(0), b.Schema(1))
	}
	if out, err := b.Test(0); err == nil || strings.Contains(string(out), "--- FAIL") || !strings.Contains(string(out), "undefined: y") {
		t.Errorf("the broken mutant: %v\n%s", err, out)
	}
	if out, err := b.Test(1); err == nil || !strings.Contains(string(out), "--- FAIL: TestMax") {
		t.Errorf("the mutant beside the broken one: %v\n%s", err, out)
	}
}

// scratchDir returns a temporary directory by the path that the go command sees, without symbolic links, so that
// the overlay names the files that it builds.
func scratchDir(t *testing.T) string {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}
