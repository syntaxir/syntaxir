//go:build !sxir_reference_position_cursor

package libgo

// posCursor makes a conversion count from the last conversion when that lies less than a block before
// it in valid UTF-8 (posIndex.curOff), and a node take the position of an offset just converted as it
// is (Parser.At). The reference build (sxir_reference_position_cursor) counts every conversion from
// the start of its block.
const posCursor = true
