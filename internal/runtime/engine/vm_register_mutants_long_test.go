//go:build sxir_long

package engine

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/pkg/bytecode"
)

// TestVMRegisterMutants mutates the Flow bodies of compiled grammars, keeps the mutants that a load
// accepts, and parses each with both VMs. The VMs index register slots without checks (mechanism
// G280) because the load rejects every body that could name a slot outside its file or read a
// register as a type it does not hold there; no mutant that a load accepts may reach a slot outside
// its file. The mutations change register operands, discard destinations (-1), retarget jumps and
// swap instructions.
//
// A mutant may still fail at run time in other ways: a register holds a value of its type that no
// compiled body would put there, such as a position or a count of children out of range, and the
// parser's state faults on it. The specification lets a runtime report such a fault as an error of
// invalid bytecode, and the test accepts it. Under the reference build of G280
// (sxir_reference_vm_unchecked_registers) an access outside a register file is a fault of its own,
// "register slot ... outside a file", which the test rejects, as it rejects a panic that leaves the
// parse. The default build has no check that could report one, so the test bites in the reference
// build. The mutants are drawn from a fixed seed, so the run is reproducible.
func TestVMRegisterMutants(t *testing.T) {
	type subject struct {
		src    string
		inputs []string
	}
	subjects := map[string]subject{
		"tiny": {"rule main = item* $$\nrule item = [a-z]+ \",\"?\n", []string{"", "a,b,c", "ab,", "a,,", "1"}},
		"lr":   {"rule main = e $$\nrule e = e \"+\" t / t\nrule t = [0-9]+ / \"(\" e \")\"\n", []string{"1+2+(3+4)", "1+", "(1", "", "1+2+3+4+5+6"}},
	}
	for name, inputs := range map[string][]string{
		"json": {`{"a":[1,2,{"b":null}],"c":"x\n"}`, `[1,`, `{"a" 1}`, `"s"`, ``},
		"csv":  {"a,b\n1,2\n", "a,\"b\n", "", "x"},
	} {
		src, err := os.ReadFile("../../../testdata/grammars/" + name + "/" + name + ".sxir")
		if err != nil {
			t.Fatal(err)
		}
		subjects[name] = subject{string(src), inputs}
	}
	const mutants = 2000 // per grammar
	for _, name := range slices.Sorted(func(yield func(string) bool) {
		for k := range subjects {
			if !yield(k) {
				return
			}
		}
	}) {
		s := subjects[name]
		t.Run(name, func(t *testing.T) {
			base := mustCompile(t, s.src)
			if base.HasMissing {
				t.Fatalf("%s has #missing, which marshalWithTrailing does not write", name)
			}
			m := base.Module()
			keys := slices.Sorted(func(yield func(int) bool) {
				for k := range m.Flows {
					if !yield(k) {
						return
					}
				}
			})
			r := rand.New(rand.NewPCG(1, uint64(len(s.src))))
			loaded, parsed := 0, 0
			for range mutants {
				k := keys[r.IntN(len(keys))]
				orig := m.Flows[k]
				f, desc := mutateFlow(r, orig)
				m.Flows[k] = f
				data := marshalWithTrailing(base, "", nil)
				m.Flows[k] = orig
				prog, err := loadMutant(data)
				if err != nil {
					if strings.HasPrefix(err.Error(), "panic: ") {
						t.Errorf("load of rule %d's body after%s: %v", k, desc, err)
					}
					continue
				}
				loaded++
				for _, in := range s.inputs {
					for _, b := range []Backend{Bytecode, BytecodeIterative} {
						if msg := parseMutant(prog, in, b); msg != "" {
							t.Errorf("%v, rule %d's body after%s, input %q: %s", b, k, desc, in, msg)
						}
						parsed++
					}
				}
			}
			if loaded == 0 {
				t.Fatalf("no mutant of %s loads", name)
			}
			t.Logf("%d of %d mutants load; %d parses", loaded, mutants, parsed)
		})
	}
}

// mutateFlow returns a copy of f with one to three mutations and their description.
func mutateFlow(r *rand.Rand, orig *bytecode.Flow) (*bytecode.Flow, string) {
	f := *orig
	f.Code = make([]bytecode.FlowInstr, len(orig.Code))
	for i, in := range orig.Code {
		in.Dst = slices.Clone(in.Dst)
		in.Args = slices.Clone(in.Args)
		f.Code[i] = in
	}
	var desc strings.Builder
	for range 1 + r.IntN(3) {
		pc := r.IntN(len(f.Code))
		in := &f.Code[pc]
		switch r.IntN(4) {
		case 0:
			if len(in.Args) > 0 {
				i := r.IntN(len(in.Args))
				in.Args[i] = r.IntN(f.Regs)
				fmt.Fprintf(&desc, " argument %d at %d", i, pc)
			}
		case 1:
			if len(in.Dst) > 0 {
				i := r.IntN(len(in.Dst))
				in.Dst[i] = r.IntN(f.Regs+1) - 1
				fmt.Fprintf(&desc, " destination %d at %d", i, pc)
			}
		case 2:
			if s, _ := in.Op.Shape(); s.Target {
				in.Target = r.IntN(len(f.Code))
				fmt.Fprintf(&desc, " target at %d", pc)
			}
		case 3:
			q := r.IntN(len(f.Code))
			f.Code[pc], f.Code[q] = f.Code[q], f.Code[pc]
			fmt.Fprintf(&desc, " swap of %d and %d", pc, q)
		}
	}
	return &f, desc.String()
}

// loadMutant loads data, reporting a panic of the load as an error that begins with "panic: ".
func loadMutant(data []byte) (prog *Program, err error) {
	defer func() {
		if x := recover(); x != nil {
			prog, err = nil, fmt.Errorf("panic: %v", x)
		}
	}()
	prog, _, err = LoadProgram(data)
	return prog, err
}

// parseMutant parses input with prog on the backend b and returns what is wrong with the outcome,
// or "": a panic that leaves the parse, or an access outside a register file, which the parse
// reports as invalid bytecode.
func parseMutant(prog *Program, input string, b Backend) (msg string) {
	defer func() {
		if x := recover(); x != nil {
			msg = fmt.Sprintf("panic: %v", x)
		}
	}()
	_, err := prog.ParseWith("", input, ParseOptions{Backend: b, Expectations: true})
	if err != nil && strings.Contains(err.Error(), "register slot") {
		return err.Error()
	}
	return ""
}
