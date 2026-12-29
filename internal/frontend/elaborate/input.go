package elaborate

import (
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// Program is the compiled program as the builder reads it. The builder depends on this interface
// and on the checker, never on the compiler that implements it.
type Program interface {
	// CoreInput returns the rules and declarations of the program (see Input). Each call returns
	// a new Input.
	CoreInput() *Input
	// Checker returns the checker of the program's types.
	Checker() *check.Checker
	// ResolveCheck returns the type a cast checks, or nil if every value fits it.
	ResolveCheck(t ast.TypeExpr) types.Ty
	// CastPos returns the line and column of a cast, for the message of a failed check.
	CastPos(t *ast.Cast) (int, int)
	// SkipSite returns the number of the #recover skip site of the repetition (core.Repeat.Site).
	SkipSite(e *ast.Repeat) int
	// ScanSite returns the number of the scan site of the repetition (core.Repeat.ScanSite).
	ScanSite(e *ast.Repeat) int
	// RunSite returns the number of the run site of the repetition (core.Repeat.Run).
	RunSite(e *ast.Repeat) int
	// RunConditions reports whether the repetition meets the conditions of a run site, also where the
	// compiler numbers no run or scan sites.
	RunConditions(e *ast.Repeat) bool
	// EnvFree reports whether the skip-run or run site is free of the environment
	// (core.Repeat.RunEnvFree).
	EnvFree(site int) bool
	// Resumable reports whether a repetition of the element e can be resumed by a Document
	// (core.Repeat.Resume), and Positional whether a rule e calls reads positions.
	Resumable(e ast.Expr) bool
	Positional(e ast.Expr) bool
	// Seeded reports whether an element of the repetition may read the current result of a growth
	// that is open where the element starts (core.Repeat.Seeded).
	Seeded(e *ast.Repeat) bool
	// MissingTokens reports that the grammar uses #missing (core.Label.MissingScope).
	MissingTokens() bool
}

// Input holds the rules and declarations that the builder reads from a program.
type Input struct {
	// Rules holds the rules and then their value-free twins; each is at the position of its ID.
	Rules []*Rule
	// Starts holds the start rules, in order.
	Starts []*Rule
	// ByName maps a name to the rule of that name (a twin has the name of its rule and is not in it).
	ByName map[string]*Rule
	// Types holds the type declarations of the grammar.
	Types map[string]ast.TypeDecl
	// Vars holds the variable declarations, nil if there are none.
	Vars *check.VarTable
}

// PredCaps tells which captures of a value-free rule record their values.
type PredCaps interface {
	// Records reports whether the capture records its value.
	Records(c *ast.Capture) bool
	// Slotted reports whether a capture that records nothing still has the slot of its name.
	Slotted(c *ast.Capture) bool
}

// Rule is a compiled rule as the builder reads it.
type Rule struct {
	ID   int
	Name string
	// Where, if not "", names the rule in the message of a failed action instead of Name.
	Where string
	Def   *ast.RuleDef
	// Body is the expression the rule matches.
	Body     ast.Expr
	Action   ast.ActionExpr
	NodeType string
	// Memo to Vars, except Plain, are the policy of the rule (core.Policy). PlainOK and ValueUnused
	// are facts of the rule (check.Rule) from which the build decides the policy's Plain and whether
	// the body builds its value (Decide).
	Memo, Transient, PlainOK, Rec, Leader, Splice, Novalue, ValueUnused bool
	Seen                                                                int
	Vars                                                                []string
	// Missing reports that the rule or a rule it calls contains a #missing literal (check.Rule.Missing),
	// so that a call of it can insert a token.
	Missing bool
	// Twin is the value-free twin of the rule, if it has one.
	Twin *Rule
	// PredCaps is nil for an ordinary rule.
	PredCaps PredCaps
	// TextCaptures holds the text captures of the rule's body (check.Rule.TextCaptures), which the
	// build marks by the name of their slot (core.Capture.Text, core.Slot.Text).
	TextCaptures map[*ast.Capture]bool
	// Projections returns the projected repetition captures of the rule (capture name to the field
	// it fills); it is not called if the module builds no projection.
	Projections func() map[string]string
}

// WhereName returns the text that names the rule in the message of a failed action.
func (r *Rule) WhereName() string {
	if r.Where != "" {
		return r.Where
	}
	return r.Name
}
