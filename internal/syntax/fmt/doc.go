// Package fmt is the grammar formatter: it prints a grammar syntax tree (or one type, parsing
// expression or action expression of it) as SyntaxIR source in the canonical layout, keeping the
// comments and the line breaks that the source owns. The entry points with a context stop at
// cancellation and discard the partial result.
package fmt
