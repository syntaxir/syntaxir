//go:build !sxir_budget_controls_reference

package engine

import (
	"strings"
	"testing"
	"unsafe"

	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime"
)

// TestFlowRegistersCounted checks that the memory count holds the registers of the Flow bodies that
// run at the most that they held at once, on both VM models: when the Flow body of the value rule of the
// JSON grammar writes extra more registers, positions that it never reads, a parse whose value calls
// nest depth deep, and one deeper where the innermost array tries an element, counts exactly the
// registers added to those calls, whatever chunks the banks of registers hold them in.
func TestFlowRegistersCounted(t *testing.T) {
	const depth, extra = 64, 256
	_, narrow := jsonFlowPrograms(t, nil)
	_, wide := jsonFlowPrograms(t, func(f *bytecode.Flow) {
		pos := make([]bytecode.FlowInstr, extra)
		for i := range pos {
			pos[i] = bytecode.FlowInstr{Op: bytecode.FlowPos, Dst: []int{f.Regs + i}}
		}
		for i := range f.Code {
			if s, _ := f.Code[i].Op.Shape(); s.Target {
				f.Code[i].Target += extra
			}
		}
		f.Regs += extra
		f.Code = append(pos, f.Code...)
	})
	in := strings.Repeat("[", depth) + strings.Repeat("]", depth)
	added := uint64((depth+1)*extra) * uint64(unsafe.Sizeof(0))
	for _, b := range []Backend{Bytecode, BytecodeIterative} {
		least := func(prog *Program) uint64 {
			return minMemory(t, func(mem uint64) error {
				_, err := prog.ParseWith("", in, ParseOptions{Backend: b, Limits: runtime.Limits{Memory: mem}})
				return err
			})
		}
		n, w := least(narrow), least(wide)
		if w != n+added {
			t.Errorf("backend %v: the least memory is %d with %d registers more per call and %d without: %d more, want the %d bytes they add", b, w, extra, n, int64(w)-int64(n), added)
		}
	}
}
