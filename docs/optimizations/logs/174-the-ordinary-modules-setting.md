# 174. The Ordinary-Modules Setting

- **Status**: Adopted
- **Date**: 2026-12-04
- **Mechanisms**: [G260](../mechanisms/G260-ordinary-vm-modules.md)
- **Flags**: `ordinary-modules`
- **Decides**: `ordinary-modules` adopted

## Problem and Mechanism

The VMs ran one module for every parse, lowered for Documents. A repetition that a Document parse
resumes then decides at its start whether it resumes its run (`RESUMEON`) and tests that decision
in every iteration before its walk (`RESUMEMORE`, `RESUMENEXT` and the walk of the run sites behind
a `JUMPFALSE`), and the functions record how far each call examined the input. A parse that is no
Document's runs all of these tests and takes none of their branches. On the JSON workload,
`JUMPFALSE` was 13% of the instructions of an ordinary parse, and the most frequent pair of
instructions after a call was a `JUMPFALSE` on the resume flag followed by another.

The other backends already leave this out of their ordinary parses. The generated Go and
TypeScript parsers lower their ordinary tables without Documents, and the closure backend tests once
per walk of a repetition whether it resumes a run, with no test in its iterations. The VMs had the
lowering options for it (Document and Resume of the Flow lowering) but always set them.

The setting `ordinary-modules` gives a program compiled from a grammar two VM modules, each built on
first use from the same Core IR and plan. The module of the parses outside Documents that observe no
rule call (the inlined family) is lowered as the Node table of a generated Go parser without Documents;
the module of Documents and traced or profiled parses (the call-preserving family) is lowered for
Documents as before. Each VM program runs the module of its family, and a compiled grammar saves
the ordinary module in parse and recognize mode and the Document module in document mode.

A module records whether it is lowered for Documents (the Documents item of the module format), so
that the contract of the two modules can be checked at load and at run: the loader refuses a
document-mode file whose module or insertion module is not marked, and a Document or a traced or
profiled parse that would run an unmarked module ends with an internal error. A module of another
mode may be marked, as every module is with the setting off. The new item moves the instruction set
to version 48. With the setting off, the module of Documents is the module of the ordinary parses,
built once.

## Reproduction

```sh
go test -run 'TestBackendClaims|TestEqualUnits' ./internal/testing/opttest
go test ./internal/driver/... ./internal/runtime/engine ./internal/runtime/document
```

The engine also checks that a Document and a traced parse take only the module of Documents, and
that a document-mode file with an unmarked module does not load.

The backend-claims test checks that turning the setting off changes the VM modules of its
witnesses and nothing that they parse, recognize or charge. The engine tests compare the results,
expectations and exact units of every backend in plain, traced and Document parses, and the
compiled-grammar tests save and load every mode.

## Axes Measured

The instructions that the recursive VM runs per byte of the bench workloads, an exact count, in a
parse from scratch of the quarter-size input with byte positions:

| Workload | Off | On | Change |
|:--|--:|--:|--:|
| JSON | 13.142 | 11.518 | −12.4% |
| CSV | 9.282 | 6.644 | −28.4% |
| XML | 14.994 | 12.223 | −18.5% |
| Arith_OperatorsRule | 11.329 | 11.329 | 0 |
| Arith_LeftRec | 21.817 | 21.817 | 0 |
| Minilang | 44.563 | 36.729 | −17.6% |
| Recovery | 43.453 | 35.990 | −17.2% |
| Outline | 23.782 | 17.689 | −25.6% |

The two arithmetic workloads have no repetition that a Document resumes. Time is not measured yet;
the next measurement window times the setting.

## Decision

Adopted in every profile. The setting keeps the units, results and errors of every parse and only
leaves out instructions that no parse of the module takes. Its cost is a second module, built only
when a program compiled from a grammar first runs a Document or a traced or profiled parse.
