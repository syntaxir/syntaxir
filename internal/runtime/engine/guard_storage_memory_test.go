//go:build !sxir_budget_controls_reference

package engine

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/checked"
	checkpkg "syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/pkg/runtime"
)

// guardStorageGrammars have an alternative whose guard skips a sequence that builds its value: the
// evaluation of the alternative fails at the first item of the sequence, before the sequence takes
// the storage of its elements. In the first the sequence is the body of a called rule, so that the
// skip also leaves out a call; in the second it is the alternative itself, whose guard every
// backend keeps.
var guardStorageGrammars = []string{`rule main = item* !.
rule item = pair / "b"
rule pair = "x" "y"
`, `rule main = item* !.
rule item = "x" "y" / "b"
`}

// TestGuardsTakeNoStorage checks that a skip by a guard leaves the memory count of the evaluation
// (record 095): the smallest Memory limit under which a parse succeeds is equal with the pass guards
// on and off, on the closure and both VMs. The evaluation of the skipped alternative fails at the
// first item of a sequence that builds its value, which takes the storage of its elements only once
// that item succeeds; a sequence that took it before its first item would count the storage of
// every failed attempt with the guards off and of none with them on. The input matches the sequence
// once first, so that the storage that the machines keep by their peak (the register banks of a
// VM) is reached at the same depth either way.
func TestGuardsTakeNoStorage(t *testing.T) {
	t.Parallel()
	in := "xy" + strings.Repeat("b", 4000)
	for _, src := range guardStorageGrammars {
		least := map[Backend][2]uint64{}
		for i, on := range []int{1, 0} {
			prog := compileGuards(t, src, on)
			for _, b := range append([]Backend{Closure}, vmBackends...) {
				m := minMemory(t, func(mem uint64) error {
					_, err := prog.ParseWith("", in, ParseOptions{Backend: b, Limits: runtime.Limits{Memory: mem}})
					return err
				})
				x := least[b]
				x[i] = m
				least[b] = x
			}
		}
		for b, x := range least {
			if x[0] != x[1] {
				t.Errorf("backend %v: the least memory is %d with the guards and %d without\n%s", b, x[0], x[1], src)
			}
		}
	}
}

// compileGuards compiles src with the pass guards set to on.
func compileGuards(t *testing.T, src string, on int) *Program {
	t.Helper()
	g, err := parseTest(src)
	if err != nil {
		t.Fatalf("syntax error: %v\n%s", err, src)
	}
	s, err := pass.Settings{}.With(corepass.PassGuards, on)
	if err != nil {
		t.Fatal(err)
	}
	c, err := checked.Compile(g, checked.Options{Settings: s, Compile: checkpkg.Options{SourceInfo: true}}, nil)
	if err != nil {
		t.Fatalf("compile error: %v\n%s", err, src)
	}
	return New(c)
}
