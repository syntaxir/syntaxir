package vmlower

import "syntaxir.dev/sxir/internal/pass"

// OrdinaryModules is the parameter of the decision of the VM tables (the split vm-tables of the
// compiler driver), which lowers the VM module of the parses outside Documents that observe no rule
// call as an ordinary parser: without the examined input of a Document and the runs of its
// repetitions (lowerdata.Options.Document and Resume). Its one site is OrdinaryModule.
const OrdinaryModules = "ordinary-modules"

// OrdinaryModule is the site of OrdinaryModules: the module of the ordinary parses of the program.
type OrdinaryModule struct{}

// The fused fields are a parameter of the bytecode lowering and of the closure engine's last step,
// which declare it under the name of the flag (FusedFields).
func init() {
	pass.Register(
		pass.Flag{Name: FusedFields, Kind: pass.KindBackend, Default: 1, Doc: "set a field of a struct literal and cover its value in one action instruction (closure, VMs)",
			Tradeoff:  "One instruction dispatch less for each field of a struct literal that an action builds",
			Mechanism: "A320", Record: 179, Backends: pass.Engines,
			Witnesses: []string{"struct literals"}},
		pass.Flag{Name: OrdinaryModules, Kind: pass.KindBackend, Default: 1, Doc: "lower the module of the parses outside Documents that observe no rule call without the examined input and the resumed runs of Documents (VMs)",
			Tradeoff:  "A second module, built when a Document or a traced parse first runs, against the instructions of the resumed runs in every repetition of an ordinary parse",
			Mechanism: "G260", Record: 174, Backends: pass.On(pass.BackendRecursiveVM, pass.BackendIterativeVM),
			Witnesses: []string{"capture frames", "recovery"}},
	)
}
