<!-- generated:facts -->
# M221: Scan Chunks

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Scans of a class under limit controls, outside suspended streams
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go, TypeScript

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `scan-chunks` | setting (flow pass) | off | speed off, memory off, size off | experiment | Go Node, Go recognizer, typed Go, TypeScript | [231](../logs/231-scan-chunks.md) |
<!-- /generated:facts -->

A parser with limit controls checks its counter of compute units at the back-edge of every loop,
which in the scan of a class is a test after every character, although the specification asks for
a check only after each chunk of at most B = 4096 units of a scan.

## Mechanism and Invariants

The `scan-chunks` Flow pass rewrites each scan loop that checks at every character into a loop over
chunks: each chunk checks once and then reads characters while the position is below its start
plus B − 3 (`flowpass.ScanCheckSpan`). A character advances the position by one to four and counts
at most as many units as it advances over, so a chunk counts at most B units on every backend and
in both position units. The statements of a character, its read, its test, its advance, its units
and the walk of its scan site, are those of the loop it replaces, so the totals, the reports and
the decision of the compute limit do not change. The character that ends the scan leaves the inner
loop below the chunk's end, and the outer loop leaves after it; a chunk that ends at its end goes on
to the next chunk.

In a generated Go parser the inner loop takes the ASCII stretch of the direct reads, bounded by the
chunk's end, as an ordinary parser's scan does.

## Scope

The scans of a class in generated Go and TypeScript parsers with limit controls, outside the
functions of a suspended stream, whose reads demand input and check there. A scan with a most count
keeps its form, and so does the VM's.

## Controls and Measurements

With the setting off, the scan checks at each character. The setting is an experiment, off by
default, until its timed run ([231](../logs/231-scan-chunks.md)).

## Evidence and Implementation

Evidence records: [231](../logs/231-scan-chunks.md).

Source owners: [`the scan-chunks Flow pass`](../../../internal/middleend/flowpass/scan_chunks.go),
[`the ASCII stretch`](../../../internal/backend/codegen/golang/print/scan_stretch.go).
