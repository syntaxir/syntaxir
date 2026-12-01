# 167. ASCII Code-Point Preparation

- **Status**: Adopted
- **Date**: 2026-11-30
- **Mechanisms**: [G115](../mechanisms/G115-ascii-code-point-preparation.md)
- **Reference control**: `sxir_reference_ascii_preparation`

## Problem and Mechanism

A parse in code points decodes its whole input before it starts: it counts
the code points to size the buffer, then decodes each into the buffer and
checks it for invalid UTF-8. In a CPU profile of the generated Go recognizer
on the 256 KB JSON input of the benchmarks, the decoding loop
held about 7% of the samples and the count about 5%.
The JSON input is not all ASCII: it has 262,220 bytes and 255,295 code
points. Of the benchmark inputs only the arithmetic one is all ASCII; CSV
has 211,425 bytes and 194,097 code points, XML 262,163 and 255,426,
Minilang 88,888 and 88,565, and Outline 83,368 and 77,845. The widening
below therefore applies to the arithmetic workloads and to all-ASCII inputs
of users, not to the JSON workload whose profile motivated it.

When the count equals the byte length, the preparation now first widens the
bytes into code points in a plain loop that checks each byte for ASCII. If
one is not, which an input of invalid bytes can be, the decoding loop
prepares the input as before. The code points, the offsets and the
validity do not change, nor do the units. The engines get the same change
in their copy of the preparation.

Printing generated bodies that read an ASCII input as bytes, without the
decoded buffer, was considered first. Generated Go reads the decoded code
points in place (`p.In`) in its literal tests and scan loops; without the
buffer every such read would fall to a library call, so that variant needs
the printers to read bytes and is a separate decision.

That variant, an ASCII view in which generated Go reads an all-ASCII input
as bytes in place, was prototyped and rejected. It needs a scan of the
whole input before the parse to know that the input is all ASCII. One
character outside ASCII wastes that scan and turns the gain off, and every
printed read needs a second path for the view. Its gain did not justify that
complexity. It would not have applied to the JSON workload either, which is
not all ASCII, so a gain estimated from that workload's profile could not
have been realized there. The code is kept as the tag
[`attempt/recognize-ascii-view`](https://github.com/syntaxir/syntaxir/tree/attempt/recognize-ascii-view).
The widening above adds neither a scan nor a printed path: it uses the
count that the preparation already makes.

## Reproduction

```sh
go test -run TestPrepareCodePoints ./pkg/runtime/libgo ./internal/runtime/state
hack/test-reference-tags.sh sxir_reference_ascii_preparation
```

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Results, units | Unit test over ASCII, invalid and multi-byte inputs; the corpus of the backend-claims test | Identical; the transcript comparison runs in the reference-tag check |
| Time, preparation alone | A 264 KB JSON-like ASCII string, count plus decode against count plus widening | About 300–430 µs before and 180–250 µs after on a loaded machine (load average 35–50); indicative only |
| Time | Generated `Recognize`, JSON (`BenchmarkRecognize/JSON/generated`) | Not established: alternating one-second rounds under load average 50 spread 3.9–7.4 ms either way. The widening does not apply to this input, which is not all ASCII, so this row cannot show it; an all-ASCII workload, such as `Arith_OperatorsRule`, can |

## Decision

Adopted, and on in the default build. It removes per-byte decoding work for
an all-ASCII input without changing what the preparation produces.
