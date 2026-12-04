//go:build sxir_reference_vm_fusion

package vm

// The reference build decodes each instruction of a body into its own operation and fuses none.
const fuseInstructions = false
