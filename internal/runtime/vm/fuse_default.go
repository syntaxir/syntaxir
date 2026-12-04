//go:build !sxir_reference_vm_fusion

package vm

// fuseInstructions reports that the decoder fuses the adjacent instructions of a body that a fused
// operation covers (fuse). The selection happens at build time.
const fuseInstructions = true
