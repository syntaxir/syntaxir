//go:build !sxir_reference_lazy_offsets

package state

// lazyOffsets lets an input prepared without offsets, as a recognition prepares it, build its offset
// table on the first text instead of while decoding. The reference build (sxir_reference_lazy_offsets)
// builds it while decoding for every code-point input.
const lazyOffsets = true
