//go:build sxir_reference_vm_unchecked_registers

package vm

import (
	"runtime"
	"testing"
)

// TestRegisterFault checks that the reference build reports an access outside a register file as a
// runtime error of its own, which the tests of loaded mutants tell from other faults.
func TestRegisterFault(t *testing.T) {
	for _, i := range []int32{-1, 2} {
		func() {
			defer func() {
				x := recover()
				if _, ok := x.(runtime.Error); !ok {
					t.Errorf("slot %d: %v is no runtime error", i, x)
				}
				if f, ok := x.(registerFault); !ok || f.Error() != "runtime error: register slot "+map[int32]string{-1: "-1", 2: "2"}[i]+" outside a file of 2 slots" {
					t.Errorf("slot %d: %v", i, x)
				}
			}()
			at(make([]int, 2), i)
		}()
	}
	if *at([]int{7, 8}, 1) != 8 {
		t.Error("slot 1 of a file of 2 slots")
	}
}
