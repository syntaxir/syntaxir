//go:build !sxir_reference_eager_input_count

package state

// LazyInputCount lets a reader parse of a source with a size in code points under the default compute
// budget start with the budget of a lower bound of its code points and count them only when its units
// pass it (BudgetControl.Lazy). The reference build (sxir_reference_eager_input_count) counts them
// before the parse.
const LazyInputCount = true
