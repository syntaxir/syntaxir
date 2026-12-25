//go:build sxir_s4 && sxir_vm_save_check && !sxir_budget_controls_reference

package engine

// s4Checker reports that the build checks every frame's saved states at its return
// (sxir_vm_save_check), which stops a mutant of a restored state that no outcome shows.
const s4Checker = true
