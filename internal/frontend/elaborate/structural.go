package elaborate

import (
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// Structural builds the untyped Core IR module of in: the control structure, the calls, the
// captures and the variable reads of its rules, with no types, shapes, twins or rule flags. Every
// rule builds its value, no repetition projects, and a cast checks nothing. The facts of the
// module (internal/middleend/corepass) read this structure only, so they are those of the typed module
// of the same rules. If origin, the module records the expression each node is built from
// (core.Module.Origin).
func Structural(in *Input, origin bool) (*core.Module, error) {
	return coreModule(structural{in}, origin, false, nil, nil)
}

// structural is the Program of a module built without a checker.
type structural struct{ in *Input }

func (s structural) CoreInput() *Input                { return s.in }
func (structural) Checker() *check.Checker            { return nil }
func (structural) ResolveCheck(ast.TypeExpr) types.Ty { return nil }
func (structural) CastPos(*ast.Cast) (int, int)       { return 0, 0 }
func (structural) SkipSite(*ast.Repeat) int           { return 0 }
func (structural) ScanSite(*ast.Repeat) int           { return 0 }
func (structural) RunSite(*ast.Repeat) int            { return 0 }
func (structural) RunConditions(*ast.Repeat) bool     { return false }
func (structural) EnvFree(int) bool                   { return false }
func (structural) Resumable(ast.Expr) bool            { return false }
func (structural) Positional(ast.Expr) bool           { return false }
func (structural) Seeded(*ast.Repeat) bool            { return false }
func (structural) MissingTokens() bool                { return false }
