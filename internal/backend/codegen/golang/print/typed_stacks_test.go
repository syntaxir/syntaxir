package print_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// typedStacksGrammar has lists of elements of a static type and of string nodes, which its rules gather on two
// scratch stacks.
const typedStacksGrammar = `type W = node[string]
type R = { Ws []W }
type F = { Rs []R }
@start
rule main F = rs:line* $$ => F{Rs: $rs.Value}
rule line R = first:word rest:(-"," w:word)* ";" => R{Ws: concat(list($first), map($rest, (r) => r.$w))}
rule word W = ([a-z]+) #atomic`

// TestTypedStacksPool checks the scratch stacks that a pooled parser keeps: nothing that a finished parse made stays
// reachable through the pool, neither after a success nor after a parse that failed or that a limit stopped with
// elements on the stacks, and the decision of a Memory limit does not depend on the parses before.
func TestTypedStacksPool(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	g, err := parseTest(typedStacksGrammar)
	if err != nil {
		t.Fatal(err)
	}
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "stacks", Start: "main", Types: true, Opt: typedLoweringOn})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(code), "Stack.Push("); n != 6 {
		t.Fatalf("the rules push at %d places, want 3 in each tier", n)
	}
	dir := t.TempDir()
	for name, text := range map[string]string{"parser.go": string(code), "stacks_test.go": typedStacksTest, "go.mod": codegentest.GoMod("stacks")} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "test", "-count=1", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

const typedStacksTest = `package stacks

import (
	"errors"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"testing"
	"weak"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

var input = strings.Repeat("ab,cd,ef;", 300)

func parse(t *testing.T, in string, memory uint64) (*F, error) {
	v, err := ParseValue(in, sxirruntime.WithLimits(sxirruntime.Limits{Memory: memory}))
	if err != nil && memory == 0 && !strings.HasSuffix(in, "!") {
		t.Fatal(err)
	}
	return v, err
}

// made parses input and returns weak pointers to a struct and a list of the result, which it drops.
func made(t *testing.T) (weak.Pointer[R], weak.Pointer[*R]) {
	v, _ := parse(t, input, 0)
	return weak.Make(v.Rs[200]), weak.Make(&v.Rs[0])
}

func TestPoolHoldsNoValue(t *testing.T) {
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	r, l := made(t)
	runtime.GC() // a collection keeps the parsers of the pool for one more
	if r.Value() != nil || l.Value() != nil {
		t.Error("the pool holds a value of a finished parse")
	}
}

// TestMemoryDecision checks that the least Memory limit under which the parse completes is the same in a fresh
// parser and after parses that left larger stacks, failed, or stopped at a limit.
func TestMemoryDecision(t *testing.T) {
	least := func(before func()) int {
		return sort.Search(1<<26, func(m int) bool {
			if m == 0 {
				return false
			}
			before()
			_, err := parse(t, input, uint64(m))
			if err != nil && !errors.Is(err, sxirruntime.ErrLimit) {
				t.Fatal(err)
			}
			return err == nil
		})
	}
	fresh := least(func() { runtime.GC(); runtime.GC() })
	for name, before := range map[string]func(){
		"larger":  func() { parse(t, strings.Repeat(input, 4), 0) },
		"failed":  func() { parse(t, input+"ab,cd!", 0) },
		"stopped": func() { parse(t, strings.Repeat(input, 4), 40000) },
	} {
		if got := least(before); got != fresh {
			t.Errorf("after a %s parse the least Memory limit is %d, in a fresh parser %d", name, got, fresh)
		}
	}
}
`
