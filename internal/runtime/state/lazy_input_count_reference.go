//go:build sxir_reference_eager_input_count

package state

// LazyInputCount is the reference form: a reader parse of a source with a size in code points counts
// its code points before the parse when the default compute budget depends on them.
const LazyInputCount = false
