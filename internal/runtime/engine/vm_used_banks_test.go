package engine

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestVMUsedBanksMissing parses with VM programs whose decoded rule bodies miss a bank in their use
// set, which a load cannot produce, to show what each build does with it (mechanism G320). A run
// takes its file only from the banks of its uses, so a body that misses one in its uses has no slots
// in it, and the parse faults on the first access in both builds. A body that misses one in its mask
// alone takes and gives back the same slots: the default build, which does not read the mask,
// parses as before, and the reference build stops at the end of the first run, whose check finds
// the bank above its top.
func TestVMUsedBanksMissing(t *testing.T) {
	src, err := os.ReadFile("../../../testdata/grammars/json/json.sxir")
	if err != nil {
		t.Fatal(err)
	}
	const input = `{"a":[1,2,{"b":null}],"c":"x\n"}`
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		prog := mustCompile(t, string(src))
		want := renderParse(prog.ParseWith("", input, ParseOptions{Backend: b}))
		if strings.Contains(want, "error:") {
			t.Fatalf("%v: the unchanged program fails: %s", b, want)
		}
		parse := func(maskOnly bool) (got string, panicked any) {
			restore := dropVMUsedBanks(t, prog, maskOnly)
			defer restore()
			defer func() { panicked = recover() }()
			return renderParse(prog.ParseWith("", input, ParseOptions{Backend: b})), nil
		}
		if got, x := parse(false); x != nil || !strings.Contains(got, "error: invalid bytecode: runtime error") {
			t.Errorf("%v, a bank missing from the uses: the parse gives %q and panics with %v, want an error of invalid bytecode", b, got, x)
		}
		got, x := parse(true)
		switch msg := fmt.Sprint(x); {
		case usedBankMarksBuild && (x != nil || got != want):
			t.Errorf("%v, a bank missing from the mask: the default build gives %q and panics with %v, want %q", b, got, x, want)
		case !usedBankMarksBuild && !strings.Contains(msg+got, "which the ending body does not use"):
			t.Errorf("%v, a bank missing from the mask: the reference build gives %q and panics with %v, want the check of its unused banks", b, got, x)
		}
	}
}

// dropVMUsedBanks prepares the VM programs of prog and removes the last bank of the uses of every
// rule body of them, or with maskOnly of its mask alone (vm.Program.DropUsedBanks). It returns the
// function that undoes it.
func dropVMUsedBanks(t *testing.T, prog *Program, maskOnly bool) (restore func()) {
	t.Helper()
	var undo []func()
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		for _, f := range []state.Family{state.Inlined, state.CallPreserving} {
			v, err := prog.prepareVM(b, f)
			if err != nil {
				t.Fatal(err)
			}
			undo = append(undo, v.DropUsedBanks(maskOnly))
		}
	}
	return func() {
		for _, u := range undo {
			u()
		}
	}
}

// renderParse renders the outcome of a parse, its tree and its error.
func renderParse(n value.Node, err error) string {
	s := ""
	if n.IsValid() {
		s = n.String()
	}
	if err != nil {
		s += "\nerror: " + err.Error()
	}
	return s
}
