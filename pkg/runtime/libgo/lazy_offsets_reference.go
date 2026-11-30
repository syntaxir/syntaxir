//go:build sxir_reference_lazy_offsets

package libgo

// The reference build builds the offset table while decoding for every code-point input.
const lazyOffsets = false
