package print_test

import (
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

func TestGuardedClassGeneration(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	for _, c := range codegentest.GuardedClassCases() {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		for _, disabled := range []bool{false, true} {
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "guarded", Start: "main", Types: true, TypedOnly: true, NoOpt: codegentest.NoOptIf(disabled, "guarded-classes")})
			if err != nil {
				t.Fatal(err)
			}
			// A class that the guard has matched consumes the character by the size the guard kept.
			if got := strings.Contains(string(code), "p.Pos += x"); got == disabled {
				t.Errorf("%s (disabled %v): a class consumes the guard's character: %v", c.Name, disabled, got)
			}
		}
	}
}

// TestGuardedClassDisabledParity compares parsers in which a guard's character is consumed by
// the first class of the alternative with parsers in which the class reads and tests it again,
// in both position units, and their errors with the engine's.
func TestGuardedClassDisabledParity(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	codegentest.GeneratedTypesCorpus(t, filepath.Join(runtime.GOROOT(), "bin", "go"), codegentest.GuardedClassCases(), common.GenOptions{NoOpt: []string{"guarded-classes"}}, 0)
}

// TestGuardedClassEligibility checks that parsers that spend budget for reading (Documents) keep the
// class reading and testing the character again, and that a parser with compute units, whose class
// consumes the guard's character, counts the input it advances over.
func TestGuardedClassEligibility(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.GuardedClassCases() {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		for _, opts := range []common.GenOptions{{NoLimitControls: true, TypedOnly: true}, {TypedOnly: true}, {Types: true}, {NoLimitControls: true, Types: true, Document: true}} {
			want := !opts.Document
			opts.Package, opts.Module, opts.Start, opts.Types, opts.Lib = "guarded", "example.com/generated", "main", true, common.LibImport
			files, err := codegentest.Generate(t, g, opts)
			if err != nil {
				t.Fatal(err)
			}
			src := string(codegentest.MergeGenerated(files))
			if got := strings.Contains(src, "p.Pos += x"); got != want {
				t.Errorf("%s (limit controls %v, document %v): a class consumes the guard's character: %v, want %v", c.Name, !opts.NoLimitControls, opts.Document, got, want)
			}
			if !opts.NoLimitControls {
				for _, m := range guardAdvance.FindAllStringSubmatch(src, -1) {
					if strings.TrimSpace(m[2]) != "p.Units += uint64("+m[1]+")" {
						t.Errorf("%s (limit controls): the class advances by %s without counting it: %q", c.Name, m[1], m[2])
					}
				}
			}
		}
	}
}

// guardAdvance matches the advance of a class over the guard's character and the line after it.
var guardAdvance = regexp.MustCompile(`(?m)^\s*p\.Pos \+= (x\d+)\n(\s*[^\n]*)$`)
