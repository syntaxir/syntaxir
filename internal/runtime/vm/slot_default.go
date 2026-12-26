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

// win is a register window of a running frame of the S4 engine: the address of its first slot,
// which wat indexes without a bounds check as at does.
type win[T any] = *T

// mkwin returns the window of the register file s.
func mkwin[T any](s []T) win[T] { return unsafe.SliceData(s) }

// wat returns the slot i of the window p.
func wat[T any](p win[T], i int32) *T {
	return (*T)(unsafe.Add(unsafe.Pointer(p), uintptr(i)*unsafe.Sizeof(*p)))
}

// winFile returns the register file of n slots whose window is p.
func winFile[T any](p win[T], n int) []T {
	if p == nil {
		return nil
	}
	return unsafe.Slice(p, n)
}
