//go:build sxir_reference_vm_unchecked_registers

package vm

// The reference build indexes the register files with bounds checks.
func at[T any](s []T, i int32) *T { return &s[i] }
