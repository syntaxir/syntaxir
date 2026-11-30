<!-- generated:facts -->
# G115: ASCII Code-Point Preparation

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Preparation of code-point input that is all ASCII
- **An eligible subset, named under Scope, of**: closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_ascii_preparation` | reference build tag | — | — | — | closure, recursive VM, iterative VM, Go Node, Go recognizer, typed Go | [167](../logs/167-ascii-code-point-preparation.md) |
<!-- /generated:facts -->

A code-point input is decoded into code points before the parse. Most inputs
are all ASCII, where each byte is its own code point, yet the decoding loop
treats every byte as the start of a UTF-8 sequence and checks it for
validity.

## Mechanism and Invariants

The preparation already counts the code points of the input to size its
buffers. When the count equals the byte length, the input is all ASCII
unless it holds invalid bytes, which also decode one by one. The
preparation then widens the bytes into code points in one plain loop and,
if the parse needs them, writes the offsets as the positions themselves.
The loop checks each byte: at the first byte beyond ASCII it stops, and the
decoding loop prepares the input from the start, so invalid UTF-8 keeps its
replacement characters and its validity. The code points, offsets and
validity are those of the decoding loop. No unit changes: input preparation
counts none.

## Scope

Code-point preparation in the engines and the generated Go library. Bytes
input is not decoded, and TypeScript has its own preparation. Under the
reference build of [G110](G110-one-pass-code-point-preparation.md) the
three-pass preparation runs without it.

## Controls and Measurements

The build tag `sxir_reference_ascii_preparation` builds the engine and the
Go library of generated parsers with every code-point input decoded, as
before. The comparison is same-source.

## Evidence and Implementation

Evidence records: [167](../logs/167-ascii-code-point-preparation.md).

Source owners: [`prepareCodePoints` and `widenASCII`](../../../pkg/runtime/libgo/input_preparation.go),
and the engine's copy in [`internal/runtime/state`](../../../internal/runtime/state/input_preparation.go).

Related mechanisms: [G110](G110-one-pass-code-point-preparation.md), [R080](R080-lazy-code-point-offsets.md).

[Optimization Catalog](../README.md)
