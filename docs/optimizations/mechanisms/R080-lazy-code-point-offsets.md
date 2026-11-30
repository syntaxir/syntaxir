<!-- generated:facts -->
# R080: Lazy Code-Point Offsets

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Code-point offsets of recognition and Documents
- **Every parser of**: closure, recursive VM, iterative VM, Go recognizer

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_lazy_offsets` | reference build tag | — | — | — | closure, recursive VM, iterative VM, Go recognizer | [165](../logs/165-lazy-offsets-in-generated-recognition.md) |
<!-- /generated:facts -->

Recognition often needs decoded characters but no token text. Deferring
code-point-to-byte offsets avoids an extra table build until text or a position
consumer needs it.

## Mechanism and Invariants

`input.buildOffs` creates the mapping on demand where it was not prepared during
decoding. Full core parses eagerly build it; Documents retain tables built
during parsing so a copy of parser input does not discard the cache. Invalid
UTF-8 retains normalized text behavior. Piece-backed Document input has its own
indexed mapping and need not use the old flat table.

## Scope

Code-point recognition in the engines and in the generated Go recognizer, and flat Document
table ownership where applicable. In generated Go, `Recognize` prepares its input without the
table and the first text builds it in the pooled buffer (`decodeSource`); `Parse`, `ParseValue` and
Documents build it while decoding. TypeScript uses its own decode/offset setup. This is not a
common lazy-offset policy for all targets.

## Controls and Measurements

The reference build tag `sxir_reference_lazy_offsets` builds the table while decoding for every
code-point input, in the engines and in the generated Go library (record 165). Requesting token
text changes the observed work, not the implementation selection.

## Evidence and Implementation

Record 030 reports lower recognition timing and about 1 MB less allocation on
selected JSON/CSV inputs; text-reading XML recognition is unchanged. It also
records and fixes the Document table-loss regression. Those historical effects
do not describe current piece-table input or every recognition grammar.

Evidence records:
[030](../logs/030-building-the-code-point-offset-table-on-demand.md).

Source owners: [`input.buildOffs and text`](../../../internal/runtime/state/input.go),
[`Document input-table retention`](../../../internal/runtime/document/document.go).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [G110](G110-one-pass-code-point-preparation.md), [A120](A120-source-token-text.md).

[Optimization Catalog](../README.md)
