# 106. A Default Memory Limit

- **Status**: Implemented
- **Author**: @ornew
- **Date**: 2026-12-24

## Summary

A parse of untrusted input is bounded by default in its nesting, its compute and the length of its input, but not in
the bytes it holds: `Limits.Memory` defaults to `Unlimited`
([record 066](066-limits-by-purpose.md), decision 4). The compute default bounds memory only through the bytes that a
compute unit can take, which is several bytes per unit at a default of `1024 · n` units, so a parse of an input of a
megabyte may hold gigabytes before it stops. A caller who parses untrusted input today has to know to set `Memory`.

This record gives `Memory` a default on every backend that has the memory limit, so that a parse with no options is
bounded in memory as it is in compute:

| Field | Default today | Default proposed |
|:--|:--|:--|
| `Compute` | `max(2^20, 1024 · n)` | unchanged |
| `Memory` | `Unlimited` | `max(M₀, k · n)` bytes |
| `Input` | 2^31−1 units | unchanged |
| `Depth` | 100,000 | unchanged |

Here `n` is the `n` of the compute default: the length of the input in the position unit, the furthest demanded
position of a stream, the text of a `Document` at each `Parse`. The constants `M₀` and `k` are chosen from the
measured memory counts of the benchmark workloads on every backend ([Choosing the Constants](#choosing-the-constants)),
so that no workload comes within a factor of the default. `Unlimited` still disables the limit. A parser generated with
`-no-limits` has no memory limit and no default, as it has no compute default.

## Motivation

### What a Default Parse Bounds Today

- **Nesting** is bounded at 100,000 recursive rule calls on every backend.
- **Compute** is bounded at `max(2^20, 1024 · n)` units.
- **Input** is bounded at 2^31−1 units, the longest input of any parse ([record 088](088-utf8-input-in-place.md)).
- **Memory** is not bounded in bytes. The memory a parse takes is at most proportional to its cost plus its input,
  outside missing-token insertion ([Time and Memory](../../../spec/runtime/parsing.md#time-and-memory)), so the compute
  default bounds it at the bytes per unit of the backend times `1024 · n`. Record 066 measured 3.5 to 7.2 counted bytes
  per unit on the generated Node parsers; at the default budget that is up to about 7 KiB of storage per unit of input,
  7 GiB for an input of a megabyte. A Document's retained caches and a stream's window are bounded by nothing but the
  same budget, renewed at every parse.

### Why Record 066 Left It Unlimited

Record 066 rejected a default because compute already bounds memory and "any factor is a guess that fails for grammars
that build large values". The first reason holds only at the loose bytes-per-unit ratio above. The second is a cost
this record accepts with a measured margin: a grammar that builds values larger than `k` bytes per unit of input is
outside the default, its parse fails with a `LimitError` of kind `LimitMemory` that names the limit, and the caller
raises it, as a caller of a grammar that is not linear raises `Compute`.

### Safe by Default

The security policy promises that "a parse bounds" what it bounds by default, and the project's description says a
parse is safe on any input. With a memory default, a parse with no options bounds its time (compute), its stack
(depth), its input and its memory, each by a default that grows with the input, and a caller opts out of each
explicitly.

## Goals

- A parse that sets no `Memory` holds at most `max(M₀, k · n)` bytes of counted storage plus one poll interval, on the
  engine's three backends, generated Go and generated TypeScript, for a batch parse, a recognition, a typed parse, a
  reader parse, a stream and a `Document`.
- No workload of the benchmark set and no conformance case reaches the default on any backend.
- The default costs no more than the measured overhead of the memory observation, and the overhead is measured on the
  typed and VM rows before it lands.

## Non-Goals

- A memory model that is the same on every backend; see [Identical Decisions](#identical-decisions).
- A bound on the caller's input string, which the caller already holds and `Input` bounds.
- A smaller default for `Input`; see [Input](#input).
- A default derived from the grammar (a static memory bound of a `Linear` grammar, record 066, "Static Bounds and the
  Classifier Default").

## Design

### The Default

`Memory`'s zero selects `max(M₀, k · n)`, resolved once per entry point as the compute default is:

- **Batch parse, recognition, typed parse, prefix parse**: `n` is the length of the input in the position unit.
- **Reader parse with a size**: `n` is its size, as for `Compute` and `Input`.
- **Stream and reader of chunks**: `n` is `d`, the number of units up to the furthest position the parser has demanded,
  and the limit rises with each demand and never shrinks, as the stream compute default does. The memory count of a
  stream is its window, which falls at each commit; the limit follows the demanded input. A stream whose elements stay
  small therefore never approaches it, and one whose window grows past `k` bytes per unit of input read so far fails,
  whatever its length. The decision depends on the demands, not on how the reader splits the input into reads, as
  the [memory limit](../../../spec/runtime/parsing.md#memory-limit) requires of every count.
- **Document**: `n` is the length of the text at each `Parse`. The count starts at the bytes the Document retains, as
  it does under an explicit limit, and if they alone exceed the default of the new text the Document drops its history
  and parses from scratch ([record 066](066-limits-by-purpose.md#documents)). A Document whose text shrinks therefore
  sheds caches it can no longer afford, and a Document that stays within the default keeps them.

The bound is relative because the input is what an attacker controls. A parse that holds `k` bytes per unit of the
input it was given amplifies the input by at most `k`, which a service sizes as it sizes the input it accepts. An
absolute default cap would bound one parse in bytes but fail every legitimate parse of a large input; it is an
alternative below.

### Choosing the Constants

`k` and `M₀` are chosen from the memory counts of the benchmark workloads: the smallest limit under which the parse
succeeds, which is its final count, on the closure, recursive bytecode and iterative bytecode backends, generated Go
(node and typed) and generated TypeScript, in code points and in bytes.

Final memory counts of the benchmark inputs (the smallest `Memory` under which the parse succeeds, found by
bisection), main at `7ed4037b4`, Go 1.27.1, darwin/arm64, `GOMAXPROCS=1`. `typed` is `ParseValue` of the generated Go
parser, `node` its `Parse`; the engine rows are `Parse`. Bytes of counted storage per byte of input, in code points
(bytes in parentheses where measured):

| Workload | Input (bytes) | Units | typed | node | closure | bytecode | iterative | Bytes per unit, largest |
|:--|--:|--:|--:|--:|--:|--:|--:|--:|
| JSON | 262,220 | 609,838 | 18.5 (18.4) | 13.2 | 20.9 | 21.0 | 21.0 (14.3) | 9.1 |
| CSV | 211,425 | 319,124 | 18.4 (18.3) | 9.9 | 17.1 | 17.2 | 17.2 (10.9) | 12.2 |
| XML | 262,163 | 543,911 | 37.1 (37.0) | 27.5 | 35.1 | 35.2 | 35.3 (28.7) | 17.9 |
| Arith, Operators Rule | 133,457 | 229,089 | 31.5 (31.5) | 24.5 | 32.4 | 32.5 | 32.9 (25.9) | 19.2 |
| Minilang | 88,888 | 276,107 | 110.9 (110.8) | 63.9 | 71.7 | 72.1 | 72.5 (65.5) | 35.7 |

The largest count is 111 bytes per unit of input (typed Minilang) and 36 bytes per compute unit. The counts of one
parse differ between backends by up to a factor of 1.9 (CSV: typed 3.89 MB, node 2.09 MB).

The constants follow from two rules:

- `k` leaves a margin of at least 8 over the largest count per unit of input: 8 · 111 = 888, rounded up to a power of
  two, `k = 1024` bytes per unit. The margin is four times the spread between backends, so a parse that some backend
  fits within an eighth of the default fits on every backend.
- `M₀` keeps the floor of the memory default from binding before the floor of the compute default: at 64 bytes per
  compute unit, more than the largest measured count (36), the 2^20 units of the compute floor take at most
  2^26 bytes, so `M₀ = 2^26` (64 MiB).

So the proposed default is `max(2^26, 1024 · n)` bytes. Under it, an allocation-heavy parse stops after it holds 1 KiB
per unit of input, where the compute default lets it run to 1024 units per unit of input at 9 to 36 bytes each.

### Interaction with the Existing Defaults

- **Controlled parses.** A finite `Memory` makes a parse controlled. The default compute budget already makes every
  parse with limit controls controlled, so the default changes no parse from uncontrolled to controlled except one that
  sets `Compute: Unlimited` and no context: today it runs without a control, and with the default it runs controlled
  for its memory. Such a caller sets `Memory: Unlimited` as well to keep the uncontrolled form.
- **Observation.** The memory count is observed at the compute checks once at least 256 units have been counted since
  the last observation, and at the end, after the context and before the compute limit
  ([Checks and Interruptions](../../../spec/runtime/parsing.md#checks-and-interruptions)). That is unchanged; the
  default makes the observation run on every controlled parse, which is the overhead to measure.
- **Pooled storage.** With a finite limit, a pooled parser started its working stacks empty, so that the count did not
  depend on what the parser parsed before. Under a default that applies to every parse, that discarded the pool on
  every parse. The count instead takes the storage a parse takes from the pool at the size a parse that started
  without it holds: a working stack that a pooled parser keeps (the stack of children, the trail, the saved captures,
  the expectation stack, the capture-frame stack and the typed scratch stacks) counts the largest storage it has had
  in use at an observation, the elements below its top or the chunks up to its top for a chunked stack, and the
  expectation arena of generated Go counts the chunks that a parse without a kept arena takes. Generated TypeScript
  already counts its working stacks by their largest length at a poll. The pool is kept and the count depends only on
  the parse. The partially used chunks of values are still not taken from the pool: they cost no allocation measurably
  (below).
- **Order of decisions.** Context first, then memory, then compute, at every check, as today.
- **`LimitError.Limit`** reports the resolved default, as it does for `Compute`.
- **Missing-token insertion** is bounded by the default as by an explicit limit.

### Identical Decisions

Compute decisions are the same on every backend because units are logical events. Memory counts are not: they count
the storage of each backend's representation, so the same parse counts different bytes on the engine, generated Go and
generated TypeScript (parsing.md, Memory Limit). A default makes that difference reachable without an option: a parse
whose count lies between two backends' counts of it succeeds on one and fails on the other.

The proposal keeps byte counts and makes the difference unreachable in practice instead of in principle: the
constants leave a margin of at least the factor between the largest and the smallest count of any workload over the
backends, so a parse that one backend fits within `k / margin` bytes per unit fits on every backend, and a parse that
fails on one backend holds within a small factor of the default on every other. The specification states that the
decision of the default, like that of an explicit `Memory`, may differ between backends for a parse whose count is
within that factor of the limit, and a conformance test checks that every workload and every conformance case parses
under the default on every backend. The alternative is a logical memory model, below.

### Input

`Input` already defaults to 2^31−1 units on every parse and every backend, checked before any work; a longer input
fails with `LimitInput`. The security policy and the README still describe it as opt-in, and are corrected. A smaller
default would reject legitimate inputs without bounding anything that the memory and compute defaults do not already
bound in proportion to the input.

### API

There is no new API. The zero of `Limits.Memory` selects the default, `Unlimited` disables it, any other value is a
cap, in Go (`runtime.Limits`, the package-local `Limits` of generated Go), TypeScript (`limits.memory`, `Unlimited`)
and the command line (`-max-memory`, where `0` is the default and `unlimited` disables it). The options merge field by
field as today.

### Generated Parsers

Generated Go resolves the default in its library (`libgo`), so a parser regenerated with this version gets it. A
parser generated with `-no-limits` has no memory limit: its zero and `Unlimited` select none, and a finite `Memory` is
an option error, as today. Generated TypeScript resolves the same formula over its model count.

### Specification Changes

- parsing.md, Default Limits: the `Memory` row and the paragraph that says why it has no default; the stream and
  Document rules for the default; the statement that the decision of the memory limit, default or explicit, may
  differ between backends near the limit.
- generated-parsers.md: the TypeScript and Go `memory` defaults and `-no-limits`.
- record 066, decision 4: amended to point here.

### Breaking Changes

- A parse that holds more than the default fails with `LimitMemory` where it succeeded. The fix is `Memory: Unlimited`
  or a larger limit.
- A parse with `Compute: Unlimited` and no context becomes controlled; `Memory: Unlimited` restores the uncontrolled
  form.
- Parsers generated before this change keep the old default until regenerated.

## Alternatives Considered

### An Absolute Default

`Memory` defaults to a constant, such as 1 GiB. It bounds one parse in bytes whatever the input, but fails every parse
of a large legitimate input, and it does not grow with a stream or a Document that grows legitimately. A relative
default with a floor bounds the amplification of the input, which is what an attacker controls.

### Relative with an Absolute Cap

`min(C, max(M₀, k · n))`. It bounds the bytes of one parse at `C` and fails the parses of inputs above `C / k`. The
input above which a parse fails is then a property of the parser, not of the caller's input policy, which `Input`
already expresses.

### A Logical Memory Model

Every backend counts the same model of the storage of a parse: a size for each logical object the specification
defines (node, list element, memo entry, frame, record, error), added at logical events, as compute units are. The
decision of a memory limit is then the same on every backend, and the real bytes of each backend are within a factor
of the model that its tests measure. It changes the meaning of an explicit `Memory` from bytes the parser takes into
use to a model of them, and it replaces the counters of every backend.

### Keep Memory Unlimited

The security policy keeps telling callers to set `Memory`. The default parse stays unbounded in bytes beyond the loose
bound of the compute default.

## Testing

- Conformance: every workload of the benchmark set and every conformance case parses under the default on every
  backend and generated parser.
- Hostile: a grammar that builds values faster than it reads input fails with `LimitMemory` under the default on every
  backend, and succeeds with `Memory: Unlimited`.
- Streams: a stream whose window stays small runs past `M₀ / k` units under the default; one whose element spans the
  input fails; the decision does not depend on the read sizes.
- Documents: a Document whose text shrinks below what its caches need drops its history and parses from scratch.
- `-no-limits` parsers accept zero and `Unlimited` and reject a finite `Memory`.

## Performance

Instructions retired per parse (`/usr/bin/time -l`, the difference of 0 and 10 parses after a first one, two
repetitions, collector off, `GOMAXPROCS=1`) and allocations per parse (least of five, after five warm parses), with
`Memory` unlimited (`off`) and at `Unlimited − 1` (`on`, a finite limit that is never reached, which is what the default
costs), main at `7ed4037b4`. No timed run yet.

| Workload | typed, instructions on/off | typed bytes-unit | iterative VM | iterative VM, bytes | recursive VM |
|:--|--:|--:|--:|--:|--:|
| JSON | 1.019 | 1.021 | 1.002 | 1.002 | 1.002 |
| CSV | 1.018 | 1.030 | 1.006 | 1.004 | 1.003 |
| XML | 1.015 | 1.016 | 1.003 | 1.002 | 1.002 |
| Arith, Operators Rule | 1.008 | 1.009 | 1.001 | 1.001 | 1.001 |
| Minilang | 1.006 | 1.006 | 1.000 | 1.001 | 1.001 |

| Workload | typed objects off → on | typed bytes off → on | iterative VM objects | iterative VM bytes |
|:--|--:|--:|--:|--:|
| JSON | 214 → 228 | 1,894,168 → 1,994,888 (+5.3%) | 545 → 566 | 3,945,408 → 4,002,000 (+1.4%) |
| CSV | 150 → 166 | 1,376,712 → 1,616,696 (+17.4%) | 292 → 316 | 2,350,960 → 2,514,048 (+6.9%) |
| XML | 191 → 206 | 2,157,896 → 2,262,712 (+4.9%) | 638 → 659 | 4,642,528 → 4,699,120 (+1.2%) |
| Arith, Operators Rule | 183 → 197 | 2,248,872 → 2,441,992 (+8.6%) | 704 → 734 | 3,821,480 → 3,886,880 (+1.7%) |
| Minilang | 237 → 254 | 1,020,544 → 1,043,600 (+2.3%) | 551 → 569 | 3,603,736 → 3,621,416 (+0.5%) |

The instructions grow by 0.6 to 3.0 % on the typed rows and by at most 0.6 % on the VM rows: the observation every
256 units and the measuring of the held storage at it. The allocations grew by 14 to 30 objects and by up to 17 % of the
bytes on every parse, because a finite limit made a pooled parser start its stacks empty; keeping the partially used
chunks of values instead changed no count. With the working stacks counted at their use
([Interaction with the Existing Defaults](#interaction-with-the-existing-defaults)), the allocations of the default are
those of an unlimited parse on every row of the table, objects and bytes alike, measured on the implementation in the
same way:

| Workload | typed objects, `Unlimited` and default | typed bytes | iterative VM objects | iterative VM bytes |
|:--|--:|--:|--:|--:|
| JSON | 214 | 1,894,184 | 549 | 3,945,640 |
| CSV | 150 | 1,376,728 | 296 | 2,351,192 |
| XML | 191 | 2,157,912 | 642 | 4,642,760 |
| Arith, Operators Rule | 183 | 2,248,888 | 708 | 3,821,712 |
| Minilang | 237 | 1,020,560 | 555 | 3,603,968 |

What remains is the observation: on the implementation the instructions grow by 0.3 to 2.6 % on the typed rows and
by at most 0.5 % on the VM rows, measured as above. Streams, Documents and generated TypeScript are not measured.

## Decisions

Decided on 2026-12-24, as recommended:

1. **The default is `max(M₀, k · n)` with `M₀ = 2^26` bytes and `k = 1024` bytes per unit.** The largest count measured
   is 111 bytes per unit, so `k` leaves a margin of about nine over it, and `M₀` covers small inputs, whose counts are
   dominated by constant storage.
2. **`n` is that of the compute default.** The length of the input in the position unit, the text of a `Document` at
   each `Parse`, and for a stream or a reader of chunks the furthest demanded position `d`, so a stream's default is
   `max(M₀, k · d)` and never shrinks. A lower bound of `n` may stand in for it until a count passes its default, as for
   compute.
3. **Counts stay the bytes of each backend's storage.** The specification states that the decision may differ between
   backends only near the limit, and a conformance test parses the corpus under the default on every backend. A
   logical memory model was rejected because it changes what an explicit `Memory` means and every counter.
4. **A stream's default follows `d`**, as its compute default does, independent of the read sizes.
5. **`Input` keeps its default of 2^31−1 units.** The security policy and the README are corrected to say so.
6. **`Compute: Unlimited` alone does not remove the memory default.** A parse without a control needs
   `Memory: Unlimited` as well.
7. **Pooled storage is counted at its size in a parse that started without it**, so the pool is kept
   ([Interaction with the Existing Defaults](#interaction-with-the-existing-defaults)).
8. **No new API.** Zero selects the default and `Unlimited` disables it; a parser generated with `-no-limits` has no
   memory limit and no default.
