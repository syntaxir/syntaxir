//go:build !sxir_reference_class_masks

package vm

// classMasks reports that the VMs test the characters below 128 of a class with the bitmap that
// they build when they load the module (Program.has). The selection happens at build time.
const classMasks = true
