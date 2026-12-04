package closure

import (
	"fmt"
	"io"

	"syntaxir.dev/sxir/internal/backend/vmlower"
	"syntaxir.dev/sxir/internal/driver/result"
	"syntaxir.dev/sxir/internal/ir/code"
	ir "syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/pass/pipe"
)

// Input is what the last step of a closure target takes: the Core module of the program after the
// Core passes, from which every family of closures is built, and its Action module, which the Action
// segment of the pipeline lowered.
type Input struct {
	Module  *ir.Module
	Actions code.At[code.Action]
}

// InputIR is the kind closure-input, which the join of the table of a closure target gives. It
// prints as its module.
var InputIR = pipe.RegisterIR(&pipe.IR[Input]{
	Name: "closure-input",
	Verify: func(in Input) error {
		if in.Module == nil {
			return fmt.Errorf("the input of closure-core has no module")
		}
		return nil
	},
	Print: func(w io.Writer, in Input) { io.WriteString(w, ir.Print(in.Module, true)) },
})

// CoreName is the name of the last step of a closure target.
const CoreName = "closure-core"

// ClassForms is the parameter of the step CoreName that tests a class in its specialized forms
// (ClassAccept); off, the class is tested by a walk of its ranges (ClassWalk). Each class of the
// module is one site of it, a ClassSite.
const ClassForms = "class-forms"

// ClassSite is a site of ClassForms: the index of a class among the classes of the Core module
// (ir.Module.Classes).
type ClassSite int

// Core is the step CoreName, the last step of the pipeline of a closure target: it returns the Core
// module of the program and its Action module for the builds of its families (Module), the Core
// module without the cancel control of the compilation, which the module that the engine keeps must
// not poll after the parse that built it, and the form of the test of each class (Module.ClassForms).
// It changes nothing in its input, which may be the kept result of a shared Core part: its result is
// a shallow copy of the module header that shares the rules, which the builds of the families only
// read (Build).
var Core = pipe.New(pipe.Def[Input, result.Output]{
	Decl: pipe.Decl{Name: CoreName, Required: true, Obligation: "The module is the optimized Core module of the program, without a cancel control, with its Action module.",
		Params: []string{ClassForms, vmlower.FusedFields}, Patterns: []string{ClassForms}},
	In: InputIR, Out: result.IR,
	Run: func(c *pipe.Ctx[Input], in Input) (result.Output, pass.PreservedSet, error) {
		if in.Actions.Module() == nil {
			return nil, pass.PreserveNone(), fmt.Errorf("internal error: the input of closure-core has no Action module")
		}
		m := *in.Module
		m.Control = nil
		forms := make([]bool, len(m.Classes))
		for i := range forms {
			forms[i] = c.Value(ClassForms) != 0 && c.Allow(ClassForms, ClassSite(i))
		}
		return &Module{Core: &m, Actions: in.Actions, ClassForms: forms, FusedFields: c.Value(vmlower.FusedFields) != 0}, pass.PreserveNone(), nil
	},
})

// Module is the output of a closure target, which every family of its closures is built from
// (Build): the optimized Core module of the program and its Action module, whose functions are the
// programs of its action sites.
type Module struct {
	Core    *ir.Module
	Actions code.At[code.Action]
	// ClassForms says for each class of Core (ir.Module.Classes), by index, whether the closures test
	// it in its specialized forms (ClassAccept) or by a walk of its ranges (ClassWalk).
	ClassForms []bool
	// FusedFields is the parameter vmlower.FusedFields of the step, with which the builds lower the
	// action programs (vmlower.ActionEnv).
	FusedFields bool
}

// Backend returns result.Closure.
func (*Module) Backend() result.Backend { return result.Closure }
