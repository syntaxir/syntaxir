<!-- generated:facts -->
# G270: Fused VM Instructions

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Frequent runs of instructions in the decoded Flow bodies of the VMs
- **An eligible subset, named under Scope, of**: recursive VM, iterative VM

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_vm_fusion` | reference build tag | — | — | — | recursive VM, iterative VM | [180](../logs/180-fused-vm-instructions.md) |
<!-- /generated:facts -->

A VM pays for each instruction it runs with one dispatch: a load of the instruction, a jump through
the table of operations and the reads of its operands. Lowered Flow bodies repeat a few short runs
of instructions, as a position followed by a constant, a scan followed by its end test or a mark
followed by a call, so a VM that dispatches once for such a run runs fewer dispatches per byte.

## Mechanism and Invariants

After a body is decoded, the decoder replaces the operation of the first instruction of each
listed run with a fused operation that does the work of the whole run. A fused operation reads
the operands, immediates and targets of the run's later instructions from those instructions,
which stay in place with their own operations, so every jump target, every index of the decoded
body and every instruction of a jump into the middle of a run are those of the unfused body. A
call that ends a run suspends the body at the call, as the call alone does. The decoder matches
the runs over the operations of the unfused body, longest run first, so runs may overlap: an
instruction that continues a run may start another.

A fused operation does what the instructions of its run do, in their order: the same writes, the
same expectations, the same charges and the same failures, and a jump out of the run leaves the
rest of it unrun. Units, results, errors and expectations are those of the unfused body.

## Scope

The decoded Flow bodies of the recursive and the iterative VM, in every parse kind: the runs that
the decoder lists, of positions and marks, constants and arithmetic, scans and their end tests,
literal guards and matches, comparisons with the conditional jumps after them, a class match with
the advance after it, the advance by a guard's size with the jump or the terminal node after it
(M010, `guarded-classes`), the return after the zeroing of a register, and the calls that branch on
their result (CALLJUMP) after a position, a mark or a reset. The list holds only runs that the parses of
the testdata grammars and of the bench workloads take; a run that none of them took, as a CALL that
does not branch after a position, is not fused. No other backend dispatches on instructions.

## Controls and Measurements

The reference build tag decodes each instruction of a module to one VM instruction. The engine's
fusion test also decodes the fused instructions of the testdata grammars and of the example grammars
of the bench workloads back within one build and compares the trees, errors, expectations and units
of their inputs, and it fails unless the parses it compares run every kind of fused run; the
reference transcript compares the witnesses of both builds.

## Evidence and Implementation

Record [180](../logs/180-fused-vm-instructions.md) reports the dispatches per byte with and without
fusion, and record [182](../logs/182-guarded-classes-in-vm-modules.md) the runs of guarded classes.

Source owners: the decoder and the interpreter of `internal/runtime/vm`.

Related mechanisms: [G280](G280-unchecked-vm-register-access.md).

[Optimization Catalog](../README.md)
