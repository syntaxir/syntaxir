# 187. Used-Bank Register Marks

- **Status**: Adopted
- **Date**: 2026-12-08
- **Mechanisms**: [G320](../mechanisms/G320-used-bank-register-marks.md)
- **Reference control**: `sxir_reference_vm_bank_marks`

## Problem and Mechanism

Each run of a Flow body takes its register file from the banks of registers, one bank for each type
of storage, and gives it back when the body ends. A run saved the tops of all ten banks before it
took its file and restored all ten when it ended, although a body uses few of them. On the JSON,
CSV and XML workloads, a CPU profile of the recursive VM put this work, with the rest of the
boundary of a rule call, among the largest costs that only the VMs have.

A run now saves and restores the tops of only the banks that its body uses. The other banks are
already at their tops when the run ends:

- The runs of the bodies nest as the calls do, in both models: a run that a body's call starts ends
  before the body continues, and a frame of the iterative VM is popped before the frame below it.
- Each run gives back what it took from each bank before the run around it ends.
- No body resumes with a run of another body still above it. Recovery, `#missing` insertion,
  resumed repetitions and streams all run inside the run of a body, with calls that nest as any
  call does. A parse that stops does so by a panic that leaves every run, and the next parse starts
  from empty banks.

So restoring a bank that a body does not use was a write of the value it already had. Which
registers a body has, their slots and what they hold do not change, and neither do the results and
units of a parse.

The control is the reference build tag `sxir_reference_vm_bank_marks`. That build saves and
restores every bank, as before. When a run ends, it also checks that each bank the body does not
use is at its saved top, and it stops with an internal error otherwise. So the transcripts of the
reference build also check the invariant that the default build relies on. A test of both builds
checks the other half, that the uses of each body are complete: it decodes every body of the
grammar corpus and checks that its uses name every bank its instructions reach.

## Applicability

| Execution profile | Status | Reason |
|:--|:--|:--|
| Recursive VM | Applied | Every run of a Flow body |
| Iterative VM | Applied | Every frame of a Flow body |
| Closure engine, generated parsers | Not applicable | No register files |

## Reproduction

```sh
go test -run 'TestBankMarks|TestBankUsesCover' ./internal/runtime/vm
go test -run 'TestBankMarks|TestBankUsesCover' -tags sxir_reference_vm_bank_marks ./internal/runtime/vm
go test -run TestVMUsedBanksMissing ./internal/runtime/engine
go test -run TestVMUsedBanksMissing -tags sxir_reference_vm_bank_marks ./internal/runtime/engine
go test ./internal/runtime/vm ./internal/runtime/engine ./internal/runtime/document
go test -tags sxir_reference_vm_bank_marks ./internal/runtime/vm ./internal/runtime/engine ./internal/runtime/document
hack/test-reference-tags.sh sxir_reference_vm_bank_marks
```

The first two commands check, in both builds, that nested runs that use different banks return every
bank to its top, also across a chunk of their own. They also check which tops a run saves, that a
run whose body gives back less than it took is caught by the check of the reference build, and that
the uses of every decoded body of `testdata/grammars`, and of a body whose only slot in a bank is
the one of its discarded destinations, name every bank that the body's instructions reach, with
enough slots. The next two parse with rule bodies that miss a bank: a bank missing from the uses
faults the parse in both builds, and a bank missing from the mask alone changes nothing in the
default build and stops the reference build at the end of the first run. The two after them run the tests of the VMs, the engine and Documents in both builds; in the reference build
every run of a body checks the banks it does not use. The last compares the transcripts of the
witnesses of both builds.

## Results

| Axis | Workloads | Baseline | Candidate |
|:--|:--|--:|--:|
| Bank tops saved and restored per run of a body | Every body | 10 and 10 | The number of banks the body uses, 1 to 10 |
| Banks used per run of a body, on average over the runs of a parse | JSON and Go, largest scaling inputs, recursive VM | 10 | 2.52 (JSON), 3.55 (Go) |
| Allocations, results, units | The witnesses and the tests of the VMs | — | Identical in both builds |
| Time | — | — | Not measured. Parse time needs a measurement window, which times the reference build |

The averages count the runs of a parse rather than the bodies of a grammar: a JSON parse of
16,776,958 bytes runs 13.1 million bodies, and a Go parse of 2,096,912 bytes 8.0 million. The
bodies without calls, which take a third of those runs (37.3% for JSON, 33.2% for Go), use 2.04 and
4.33 banks per run. These figures are an observation from one parse of each input on the recursive VM at commit
c5d3ec86f, counted with a temporary counter in the VM that is not kept, so no command here
reproduces them.

## Correctness and Tradeoffs

The mechanism removes work and adds none: a run saves the top of a bank it uses where it takes its
file from that bank. It relies on the runs nesting, which the reference build checks at the end of
every run. Both builds rely on the uses of each body being complete, which a test checks in both
builds for every body of the grammar corpus. A run that gives back less than it took leaves a bank
above its top in both builds. With
the mechanism the bank stays there until the parse ends, rather than until the run around it ends.
The reference build stops at the first such run.

## Decision and Limits

Adopted on both VMs. Time is to be measured in a measurement window against the reference build.
