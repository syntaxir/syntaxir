package code

import "errors"

// Types are the types of the declarations and expressions of a function (FuncTypes).
type Types struct {
	// Lets holds the types of the names of each Let, in order.
	Lets map[*Let][]Type
	// Exprs holds the type of each expression that has one value.
	Exprs map[Expr]Type
}

// FuncTypes checks the function f of the module m as Verify does and returns the types of its Lets
// and of its expressions of one value, or the violations it finds.
func FuncTypes(m *Module, f *Func) (*Types, error) {
	ts := &Types{Lets: map[*Let][]Type{}, Exprs: map[Expr]Type{}}
	v := &verifier{m: m, types: ts}
	v.fn(f)
	if err := errors.Join(v.errs...); err != nil {
		return nil, err
	}
	return ts, nil
}
