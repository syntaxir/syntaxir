# 181. Unchecked VM Register Access

- **Status**: Adopted
- **Date**: 2026-12-05
- **Mechanisms**: [G280](../mechanisms/G280-unchecked-vm-register-access.md)
- **Reference control**: `sxir_reference_vm_unchecked_registers`

## Problem and Mechanism

The interpreters of the VMs read and write the register files of a body through slice indexes,
and Go checks each index against the length of the file. A loaded body can name no slot outside
its file:

- The load rejects a Flow body that names a register outside its frame or reads a register as a
  type that it does not hold there.
- The decoder first checks that each instruction has the registers of its operation and that each
  register is within the frame. It gives a register a slot in a bank only for a type that the
  register holds, numbering the slots of each bank from zero to the bank's count for the body, and
  stops with an internal error if an operand would name a register with no slot of its type. So a
  module that a compiler built with a body that a load would reject stops at decoding.
- A run of the body takes a file of that many slots of each bank before its first instruction.

The interpreters now index the slots of the register files without the check. Indexes of the
program's tables keep theirs.

The control is the reference build tag `sxir_reference_vm_unchecked_registers`, under which every
register access is checked again; like the representation of the banks, the access is decided when
the VM is built, not by a setting of a compiled module.

## Reproduction

```sh
go test -run 'TestCompiledRegisterOutOfRangeRejected' ./internal/runtime/engine
go test -run 'TestDecodeRegisterCounts' ./internal/runtime/vm
go test -race -gcflags=all=-d=checkptr ./internal/runtime/vm
go test -race -gcflags=all=-d=checkptr -tags sxir_reference_vm_unchecked_registers ./internal/runtime/vm
go build -gcflags='syntaxir.dev/sxir/internal/runtime/vm=-d=ssa/check_bce/debug=1' ./internal/runtime/vm
hack/test-reference-tags.sh sxir_reference_vm_unchecked_registers
go test -tags sxir_long,sxir_reference_vm_unchecked_registers -run TestVMRegisterMutants ./internal/runtime/engine
```

The first command loads modules whose main body names an argument or a destination past its frame or
below -1, has a frame smaller than its registers, or reads a node from a register of integers, and
expects a load error and no parse. The second decodes bodies with registers that are not those of
their operations or outside the frame, and expects the decoder to stop. The next two run the VM
tests with the race detector and the pointer checks of unsafe arithmetic in both builds. The fifth
lists the bounds checks that the compiler keeps, and the last compares the transcripts of the
witnesses of both builds. The last parses the Flow body mutants that a load accepts on both VMs in
the reference build, which reports an access outside a register file as a fault of its own. The
test accepts the other faults that a mutant can cause: a register of the right type may hold a
value that no compiled body puts there, and the parser's state reports it as invalid bytecode.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Bounds checks | The interpreter of the Flow bodies | 288 in the reference build, 63 with the mechanism; the rest index tables of the program and the parser state. With the fused operations of [G270](../mechanisms/G270-fused-vm-instructions.md), 353 and 69 |
| Results, units | The witnesses and the tests of the VMs | Identical in both builds |
| Time | — | Not measured. Parse time needs a measurement window, which times the reference build |

## Decision

Adopted on both VMs. The bound of every register slot holds by the load and the decoder, so the
checks are work no parse needs; the reference build keeps them for comparison and bisection.
