//go:build !sxir_reference_position_cursor

package libgo

// posCursor makes the run that a parser converts inline follow the conversions of the parse
// (Parser.moveRun). The reference build (sxir_reference_position_cursor) keeps the run on the ASCII
// prefix of the input, and converts every other offset through the index.
const posCursor = true
