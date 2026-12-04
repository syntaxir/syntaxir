//go:build !sxir_reference_vm_unchecked_registers

package vm

import "unsafe"

// at returns the slot i of the register file s of a running Flow body without a bounds check. The
// decoder gives every operand of a decoded instruction a slot below the number of slots of its body
// in the bank, and every run of the body takes that many slots, so no operand of a module, loaded
// or compiled, reaches past its file (decodeFlow, bank.push).
func at[T any](s []T, i int32) *T {
	return (*T)(unsafe.Add(unsafe.Pointer(unsafe.SliceData(s)), uintptr(i)*unsafe.Sizeof(*new(T))))
}
