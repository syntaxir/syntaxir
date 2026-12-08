//go:build sxir_reference_vm_bank_marks

package vm

// The reference build saves and restores the tops of every bank of registers at each run of a Flow
// body, and checks that the banks its body does not use are at their tops when it ends.
const usedBankMarks = false
