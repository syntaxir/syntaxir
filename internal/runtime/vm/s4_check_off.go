//go:build !sxir_vm_save_check

package vm

import "syntaxir.dev/sxir/internal/runtime/state"

// s4SaveCheck reports the checker build of the engine's save sets (s4_check_on.go).
const s4SaveCheck = false

type s4Saved struct{}

func s4SaveAll(*state.Parser, int) s4Saved                             { return s4Saved{} }
func s4CheckSaved(*state.Parser, *state.Rule, saveSet, *s4Saved, bool) {}
