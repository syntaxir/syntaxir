# 180. Fused VM Instructions

- **Status**: Adopted
- **Date**: 2026-12-05
- **Mechanisms**: [G270](../mechanisms/G270-fused-vm-instructions.md)
- **Reference control**: `sxir_reference_vm_fusion`

## Problem and Mechanism

The VMs dispatch once for each decoded instruction, and the lowered Flow bodies repeat a few short
runs of instructions on every byte. On the JSON workload, a position followed by a constant, a scan
of a class followed by the test of its end, and the zeroing of a register followed by a return
were each among the most frequent pairs of instructions, and the calls of the bodies mostly
followed a position, a mark or a reset.

After a body is decoded, the decoder now gives the first instruction of each listed run of two to
four instructions a fused operation that does the work of the run. The later instructions of the
run keep their places and operations, so jumps into the run and the indexes of the body do not
change, and the fused operation reads their operands and targets there. A fused call suspends
the body at the call, as the call alone does.

The fusion has no setting: the VMs decode a module when they load it, so a compiled module would
have to carry the choice, which needs a format change for a reference comparison. The control is
the reference build tag `sxir_reference_vm_fusion`, under which the decoder fuses nothing.

## Reproduction

```sh
go test -run 'TestVMFusionPinned|TestFuse' ./internal/runtime/engine ./internal/runtime/vm
go test -tags sxir_reference_vm_fusion ./internal/runtime/vm ./internal/runtime/engine
hack/test-reference-tags.sh sxir_reference_vm_fusion
```

The first command decodes the fused instructions of the testdata grammars and of the example
grammars of the bench workloads back within one build, compares the trees, errors, expectations
and units of both VM models on their inputs, and fails unless every kind of fused run is fused and
run by some parse that it compares, which it finds by making the instructions of each kind traps
in turn. It also checks the fused operations of single runs, with a jump into one. The second runs
the tests of the VMs without fusion. The third compares the transcripts of the witnesses of both
builds.

## Axes Measured

The dispatches that the recursive VM runs per byte of the bench workloads, an exact count taken
with a counter in the dispatch loop of a scratch build, in a parse from scratch of the
quarter-size input with byte positions, with ordinary modules (record 174):

| Workload | Unfused | Fused | Change |
|:--|--:|--:|--:|
| JSON | 11.518 | 8.555 | −25.7% |
| CSV | 6.644 | 5.247 | −21.0% |
| XML | 12.223 | 9.381 | −23.3% |
| Arith_OperatorsRule | 11.329 | 7.868 | −30.6% |
| Arith_LeftRec | 21.817 | 15.805 | −27.6% |
| Minilang | 36.729 | 28.825 | −21.5% |
| Recovery | 35.990 | 28.139 | −21.8% |
| Outline | 17.689 | 12.260 | −30.7% |

A fused operation does the work of all of its run, so the count of dispatches falls by more than
the work of a parse does. Time is not measured yet; the next measurement window times the
reference build.

## Decision

Adopted on both VMs. The fused operations keep the units, results, errors and expectations of
the unfused body, which the pin test compares within one build for every kind of fused run.
