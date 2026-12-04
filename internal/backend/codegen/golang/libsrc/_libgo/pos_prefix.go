//go:build !sxir_reference_ascii_positions

package libgo

// posASCIIPrefix makes every offset in the ASCII prefix of a code-point input its own position, without
// a conversion: the index and the window of a stream track where the prefix ends, and the parser
// compares an offset with it before it converts (Parser.posFast). The reference build
// (sxir_reference_ascii_positions) converts every offset through the index or the marks of the stream.
const posASCIIPrefix = true
