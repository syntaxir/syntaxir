//go:build !sxir_reference_index_ahead

package libgo

// posAhead is the number of blocks that the index builds ahead of the block a conversion needs, so
// that the conversions of a parse that builds a tree, most of them at its frontier, build the index
// in steps of posAhead blocks instead of one call per block. The reference build
// (sxir_reference_index_ahead) builds through the block of the conversion only.
const posAhead = 64
