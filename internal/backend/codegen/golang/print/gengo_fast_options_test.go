package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestFastTierOptionsApplyOnce checks that the options of a call of an entry point with a fast tier apply once, whether
// the fast tier completes the parse, bails out or refuses it, and that options that are invalid, panic, cancel the
// parse or ask for a report behave as in the parser without the fast tier, with limit controls and without them.
func TestFastTierOptionsApplyOnce(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated code")
	}
	codegentest.OmitExpectations(t)
	g, err := parseTest("type Word = { Text string }\n@start\nrule main Word = t:([a-z]+ \";\") #atomic $$ => Word{Text: text($t)}\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, noLimits := range []bool{false, true} {
		t.Run(fmt.Sprintf("no limits %v", noLimits), func(t *testing.T) {
			t.Parallel()
			if noLimits {
				codegentest.PinOrdinary(t)
			} else {
				codegentest.NeedsBudgetControls(t)
			}
			codegentest.OmitExpectations(t)
			dir := t.TempDir()
			write := func(name, text string) {
				path := filepath.Join(dir, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("go.mod", codegentest.GoMod("optionstest"))
			for fast, pkg := range []string{"exact", "fast"} {
				code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main", Types: true, Recognize: true, NoLimitControls: noLimits, Opt: map[string]int{print.FastTier: fast}})
				if err != nil {
					t.Fatal(err)
				}
				if got := strings.Count(string(code), "StartFast(") - strings.Count(string(code), "func StartFast(") - strings.Count(string(code), "func TStartFast("); got != 3*fast {
					t.Fatalf("%s: %d entry points start a fast tier, want %d", pkg, got, 3*fast)
				}
				write(pkg+"/parser.go", string(code))
				write(pkg+"/calls.go", strings.ReplaceAll(fastOptionsCalls, "PKG", pkg))
			}
			write("main.go", fastOptionsMain)
			cmd := childexec.Command("go", "run", ".")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
			if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "" {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
}

// fastOptionsCalls is the outcome of each entry point of a generated parser on each input with each set of options,
// with the calls whose first option did not apply once.
const fastOptionsCalls = `package PKG

import (
	"context"
	"fmt"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

type stop struct {
	context.Context
	value any
}

func (c stop) Done() <-chan struct{} { return make(chan struct{}) }
func (c stop) Err() error            { panic(c.value) }

func Outcomes() (out []string, once []string) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	entries := []struct {
		name string
		run  func(string, ...sxirruntime.ParseOption) (any, error)
	}{
		{"Recognize", func(in string, o ...sxirruntime.ParseOption) (any, error) { return nil, Recognize(in, o...) }},
		{"Parse", func(in string, o ...sxirruntime.ParseOption) (any, error) { v, err := Parse(in, o...); return v, err }},
		{"ParseValue", func(in string, o ...sxirruntime.ParseOption) (any, error) { v, err := ParseValue(in, o...); return v, err }},
	}
	var report uint64
	options := []struct {
		name string
		opts []sxirruntime.ParseOption
	}{
		{"none", nil},
		{"finite memory", []sxirruntime.ParseOption{sxirruntime.WithLimits(sxirruntime.Limits{Memory: 1 << 30})}},
		{"input limit", []sxirruntime.ParseOption{sxirruntime.WithLimits(sxirruntime.Limits{Input: 1})}},
		{"missing tokens", []sxirruntime.ParseOption{sxirruntime.WithMissingTokens(1)}},
		{"compute limit", []sxirruntime.ParseOption{sxirruntime.WithLimits(sxirruntime.Limits{Compute: 2})}},
		{"invalid depth", []sxirruntime.ParseOption{sxirruntime.WithLimits(sxirruntime.Limits{Depth: sxirruntime.Unlimited})}},
		{"context", []sxirruntime.ParseOption{sxirruntime.WithContext(context.Background())}},
		{"canceled context", []sxirruntime.ParseOption{sxirruntime.WithContext(canceled)}},
		{"context that panics", []sxirruntime.ParseOption{sxirruntime.WithContext(stop{context.Background(), "context"})}},
		{"option that panics", []sxirruntime.ParseOption{func(*sxirruntime.ParseOptions) { panic("option") }}},
		{"report", []sxirruntime.ParseOption{sxirruntime.WithComputeReport(&report)}},
		{"report and canceled context", []sxirruntime.ParseOption{sxirruntime.WithComputeReport(&report), sxirruntime.WithContext(canceled)}},
	}
	for _, e := range entries {
		for _, in := range []string{"abc;", "abc", "", "abc;x"} {
			for _, o := range options {
				name := fmt.Sprintf("%s(%q), %s", e.name, in, o.name)
				calls := 0
				report = 77
				result := func() (s string) {
					defer func() {
						if x := recover(); x != nil {
							s = fmt.Sprint("panic ", x)
						}
					}()
					v, err := e.run(in, append([]sxirruntime.ParseOption{func(*sxirruntime.ParseOptions) { calls++ }}, o.opts...)...)
					return fmt.Sprintf("%v, %T %v", v, err, err)
				}()
				out = append(out, fmt.Sprintf("%s: %s, report %d", name, result, report))
				if calls != 1 {
					once = append(once, fmt.Sprintf("PKG: %s: an option applied %d times", name, calls))
				}
			}
		}
	}
	return out, once
}
`

const fastOptionsMain = `package main

import (
	"fmt"
	"strings"

	"optionstest/exact"
	"optionstest/fast"
)

func main() {
	e, once := exact.Outcomes()
	f, more := fast.Outcomes()
	for _, p := range append(once, more...) {
		fmt.Println(p)
	}
	for i := range e {
		// The names of the types hold the name of the package.
		if x, y := strings.ReplaceAll(e[i], "exact.", ""), strings.ReplaceAll(f[i], "fast.", ""); x != y {
			fmt.Printf("without the fast tier %s\nwith it               %s\n", x, y)
		}
	}
}
`
