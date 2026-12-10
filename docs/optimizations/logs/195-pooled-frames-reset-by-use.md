# 195. Pooled VM Frames Reset by Use

- **Status**: Adopted
- **Date**: 2026-12-10
- **Mechanisms**: [G370](../mechanisms/G370-pooled-frames-reset-by-use.md)
- **Reference control**: `sxir_reference_vm_frame_reset`

## Problem and Mechanism

The iterative VM runs each Flow body in a frame from a pool. The frame is 456 bytes on a 64-bit
build: the files of the ten banks of registers, the tops it saved, the state of a plain call and
the position and result of its run. A run cleared the whole frame when it took it and again when
the frame was released, so about 900 bytes, most of them pointers, were written per run of a body.
A CPU profile of the iterative VM on the largest JSON input of the scaling workloads put the clear
at the take at 8% of the parse, and at 6% on the largest Go input. Those shares are an observation
from untimed profiles in the shared class at commit 73d3fc0c1, before G320, taken with a scratch
harness that is not kept, so no command here reproduces them.

A frame of the pool is now zero, and a run writes and clears only what it sets: its rule, body and
commit state, the scalar fields of the run, the state of a plain call when it is one, and the files
and saved tops of the banks its body uses. The banks a run takes files from are those its body uses
(G320), so the files of every other bank are still empty when the frame is released, and the frame
returns to zero. A run sees nothing of an earlier run of the frame, and the pool keeps no registers
or results alive, as with the full clear.

On the JSON input a run of a body uses 2.52 banks on average and on the Go input 3.55 (log 187,
which says how these were counted), so a run
writes about 56 bytes of scalars and 32 bytes per used bank at the take and again at the release:
about 270 and 340 bytes per run, against about 900.

The control is the reference build tag `sxir_reference_vm_frame_reset`. That build clears the whole
frame at both points, as before. At each release it also checks that clearing what the run set
would have left the frame zero, and it stops with an internal error otherwise, so the transcripts
of the reference build check the invariant on every frame they release.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Iterative VM | Applied | Every frame of a Flow body |
| Recursive VM | Not applicable | The state of a run is a local variable of its Go call |
| Closure engine, generated parsers | Not applicable | No register files |

## Reproduction

```sh
go test -run 'TestFrameReset|TestBankMarks|TestBankUsesCover' ./internal/runtime/vm
go test -run 'TestFrameReset|TestBankMarks|TestBankUsesCover' -tags sxir_reference_vm_frame_reset ./internal/runtime/vm
go test ./internal/runtime/vm ./internal/runtime/engine ./internal/runtime/document
go test -tags sxir_reference_vm_frame_reset ./internal/runtime/vm ./internal/runtime/engine ./internal/runtime/document
hack/test-reference-tags.sh sxir_reference_vm_frame_reset
```

The first two commands release frames of bodies over every bank in both builds and check that each
released frame is zero, also when the body of the next run uses other banks. They also check that a
release that misses a bank the run took is caught by the check of the reference build. The next two
run the tests of the VMs, the engine and Documents in both builds; in the reference build every
released frame is checked. The last compares the transcripts of the witnesses of both builds.

## Results

| Axis | Workloads | Baseline | Candidate |
|:--|:--|--:|--:|
| Bytes of a frame written per run of a body | JSON, Go (largest scaling inputs) | About 900 | About 270 (JSON), 340 (Go) |
| Allocations, results, units | The witnesses and the tests of the VMs | — | Identical in both builds |
| Time | — | — | Not measured. Parse time needs a measurement window, which times the reference build |

## Correctness and Tradeoffs

A release that missed a field the run set would leave it in the pool, where the next run of the
frame could see it. The reference build checks every release for that. The release relies on the
uses of each body naming every bank its run takes files from, which G320 and its test of the grammar
corpus check in both builds.

## Decision and Limits

Adopted on the iterative VM. Time is to be measured in a measurement window against the reference
build.
