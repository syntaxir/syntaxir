//go:build sxir_reference_class_masks

package vm

// The reference build tests every character of a class by a walk of the class's ranges and builds
// no bitmaps.
const classMasks = false
