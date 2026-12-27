<!-- generated:facts -->
# M080: Direct Code-Point Access

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Direct generated Go bodies over code points
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `direct-reads` | setting (printer) | on | speed on, memory on, size on | adopted (speed, memory, size) | Go Node, Go recognizer, typed Go | [152](../logs/152-the-direct-reads-setting.md) |
<!-- /generated:facts -->

Eligible generated Go bodies can read an ASCII character of the input in place
instead of calling the general `peek` helper for every test. Generated
TypeScript parsers match the characters of a scan loop, and the library reads the
next character, over the code points that the parser prepared. The guard of an
alternative that begins with an exact literal compares its first character there
too.

## Mechanism and Invariants

Direct classes, dot, scan loops and choice guards read the byte at the offset
of the parse in the UTF-8 input (`p.Src[p.Pos]`) when it is within the input and
ASCII, which is the character and one unit wide in both position units
([design record 088](../../design/records/088-utf8-input-in-place.md)).
Otherwise they call `peek`, which decodes the character and handles the end of
the input and invalid bytes.

A TypeScript parse in code points holds the prepared code points of its input
in a field of its own (`Parser.inPlace`), which is empty for every parse that
reads each character with `peek`: a parse in bytes, a stream, whose buffer
moves, and a Document or observed parse, whose terminals record what they
examine. The library's `peek`, `matchChar` and `matchLiteral` read it first. A
scan loop begins with a stretch: a loop over the code points in locals that
stores the position, the count of compute units and the count of matched
characters once, after the run. The stretch ends the scan loop at the character
that ends the run. It stops before each character whose iteration would poll the
limit controls and before the one at which a scan site looks for the record of
its walk, and the iteration of the scan loop makes those as before. The results,
the units and the points at which a limit, a cancellation or the memory count is
observed are those of the loop without the stretch.

## Scope

Eligible generated Go Node and typed direct bodies, in both position units.
A parse that does not read a string in place (a stream, or a Document in
code points) takes the fallback. In generated TypeScript, parses in code points from
scratch, and the scan loops whose iterations only advance and count
characters. Closure and the VMs do not use this access route.

## Controls and Measurements

`direct-reads` off prints every read of the next character as the library's
read (`PeekOrdinary` in an ordinary parse, `Peek` where a Document may run the
body) instead of the in-place read with that call as its fallback. The ASCII
stretch of a scan loop is one of these reads: it is a site of the setting of its
own, decided when its loop is printed, so off, the loop reads each character
with the library's read. Everything
else about the body stays the same, so the comparison isolates the read; the
in-place literal comparisons are `inline-literals`, a separate control. Record
152 measures the setting within each profile. In TypeScript, off prints no
stretch, and the library's terminals read as they do for a parse in bytes; the
stretch of each scan loop and the guard of each exact literal are sites of the
setting, and the reads of the library are one site.

## Evidence and Implementation

Record 061 historically measures typed JSON 3.75 to 3.30 ms and XML 4.41 to 3.99
ms. Node support arrives through later direct-body lowering, so those typed
figures do not quantify Node or Bytes benefits.

Evidence records: [061](../logs/061-reading-code-points-directly-in-direct-rules.md),
[152](../logs/152-the-direct-reads-setting.md).

Source owners: the Flow lowering package, the generated-parser library (`pkg/runtime/libgo`), and the
TypeScript printer and library (`internal/backend/codegen/typescript`).

The [comparison policy](../../design/records/024-optimization-mechanism-controls.md)
distinguishes same-source controls, historical changes and full checkpoints.

Related mechanisms: [M130](M130-short-literal-comparisons.md).

Related designs: [Go Node Bodies](../../design/implementation/go-node-bodies.md), [Typed Go Printing](../../design/implementation/typed-go-printing.md).

[Optimization Catalog](../README.md)
