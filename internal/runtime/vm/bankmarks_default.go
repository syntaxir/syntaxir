//go:build !sxir_reference_vm_bank_marks

package vm

// usedBankMarks reports that a run of a Flow body saves and restores the tops of the banks of
// registers that its body uses only (regFiles.take, regFiles.leave). The selection happens at build
// time.
const usedBankMarks = true
