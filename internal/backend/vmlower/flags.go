package vmlower

import "syntaxir.dev/sxir/internal/pass"

// The fused fields are a parameter of the bytecode lowering and of the closure engine's last step,
// which declare it under the name of the flag (FusedFields).
func init() {
	pass.Register(
		pass.Flag{Name: FusedFields, Kind: pass.KindBackend, Default: 1, Doc: "set a field of a struct literal and cover its value in one action instruction (closure, VMs)",
			Tradeoff:  "One instruction dispatch less for each field of a struct literal that an action builds",
			Mechanism: "A320", Record: 179, Backends: pass.Engines,
			Witnesses: []string{"struct literals"}},
	)
}
