//go:build sxir_s4 && !sxir_vm_save_check && !sxir_budget_controls_reference

package engine

// s4Checker reports that the build checks every frame's saved states at its return; see
// s4_checker_on_test.go.
const s4Checker = false
