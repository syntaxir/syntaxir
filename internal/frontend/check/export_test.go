package check

import (
	"syntaxir.dev/sxir/internal/diagnostic"
)

// CountTypeReads makes c count each of its reads of the type declarations in *reads.
func CountTypeReads(c *Checker, reads *int) { c.typeReads = func() { *reads++ } }

// CheckTypes checks the types of the whole grammar.
func CheckTypes(prog *Checker, errs *diagnostic.ErrorList) {
	CheckTypesControlled(prog, errs, nil)
}
