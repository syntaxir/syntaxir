//go:build sxir_reference_vm_unchecked_registers

package vm

import "fmt"

// The reference build indexes the register files with bounds checks. A slot outside its file panics
// with a registerFault, a runtime error that the engine reports as invalid bytecode as it reports
// the others, whose text tells a register access from a fault elsewhere, such as an index of the
// parser's state taken from a register.
func at[T any](s []T, i int32) *T {
	if i < 0 || int(i) >= len(s) {
		panic(registerFault{slot: i, n: len(s)})
	}
	return &s[i]
}

// registerFault is the runtime error of an access to the slot slot of a register file of n slots.
type registerFault struct {
	slot int32
	n    int
}

func (registerFault) RuntimeError() {}

func (e registerFault) Error() string {
	return fmt.Sprintf("runtime error: register slot %d outside a file of %d slots", e.slot, e.n)
}

// win is a register window of a running frame of the S4 engine: its register file, which wat
// indexes with the bounds check of at.
type win[T any] = []T

// mkwin returns the window of the register file s.
func mkwin[T any](s []T) win[T] { return s }

// wat returns the slot i of the window p.
func wat[T any](p win[T], i int32) *T { return at(p, i) }

// winFile returns the register file of n slots whose window is p.
func winFile[T any](p win[T], n int) []T { return p }
