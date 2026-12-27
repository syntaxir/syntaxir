//go:build !sxir_reference_ascii_positions

package libgo

// posASCIIPrefix makes every offset in the ASCII prefix of a code-point input its own position, without
// a conversion: the index, the chunks of a Document and the window of a stream track where the prefix
// ends, and the parser takes an offset below it as it is (Parser.posFast), inline while its run holds
// the prefix (Parser.setFast). The reference build
// (sxir_reference_ascii_positions) converts every offset through the index of the input or of the stream.
const posASCIIPrefix = true
