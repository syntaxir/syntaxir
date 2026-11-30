//go:build !sxir_reference_ascii_preparation

package state

// asciiPreparation lets the preparation of a code-point input that is all ASCII write its bytes as
// code points without decoding them (widenASCII). The reference build (sxir_reference_ascii_preparation)
// decodes every input.
const asciiPreparation = true
