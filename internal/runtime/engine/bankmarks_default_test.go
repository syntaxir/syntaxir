//go:build !sxir_reference_vm_bank_marks

package engine

// usedBankMarksBuild reports whether the VMs save and restore only the banks a body uses (mechanism
// G320), as in the default build.
const usedBankMarksBuild = true
