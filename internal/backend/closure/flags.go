package closure

import "syntaxir.dev/sxir/internal/pass"

// The class forms are a parameter of the closure builder, which declares it under the name of the
// flag (ClassForms).
func init() {
	pass.Register(
		pass.Flag{Name: ClassForms, Kind: pass.KindBackend, Default: 1, Doc: "test a character class in its specialized forms: constant comparisons for one or two ranges, an ASCII bitmap for more (closure)",
			Tradeoff:  "A comparison or a bit test against a walk of the class's ranges for every character",
			Mechanism: "M020", Record: 156, Backends: pass.On(pass.BackendClosure),
			Witnesses: []string{"class forms"}},
	)
}
