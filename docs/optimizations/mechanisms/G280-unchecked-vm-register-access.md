<!-- generated:facts -->
# G280: Unchecked VM Register Access

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Register operands of the instructions of the VMs
- **Every parser of**: recursive VM, iterative VM

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_vm_unchecked_registers` | reference build tag | — | — | — | recursive VM, iterative VM | [181](../logs/181-unchecked-vm-register-access.md) |
<!-- /generated:facts -->

The VMs read and write a register at almost every instruction, each through an index into the file
of a bank. Go checks every index against the length of the file, although a loaded body can name
no slot outside it, so the checks are work that no parse needs.

## Mechanism and Invariants

The interpreters index the slots of a register file without a bounds check. The bound holds by
construction:

- The load rejects a module whose Flow body names a register outside its frame or reads a register
  as a type that it does not hold there ([Load-Time
  Validation](../../../spec/bytecode/README.md#load-time-validation)).
- The decoder first checks that each instruction has the registers of its operation and that each
  register is within the frame, and stops with an internal error otherwise. It gives a register a
  slot in a bank only for a type that the register holds in the body, numbering the slots of each
  bank from zero to the bank's count for the body, and stops with an internal error if an operand
  would name a register with no slot of its type.
- A run of the body takes a file of that count of slots of each bank it uses before its first
  instruction, and keeps it until the run ends.

So every slot that an instruction reads or writes is within the file of its run. The decoder holds
the bound on its own: a body that a loaded module cannot have, with a register outside its frame or
with registers that are not those of its operation, stops the decoding of a module that a compiler
built rather than run.

## Scope

Every register operand of the instructions of the recursive and the iterative VM. Indexes that are
not register slots, as those of the program's tables, keep their checks. No other backend has
register files.

## Controls and Measurements

The reference build tag indexes every register with a bounds check, and reports an access outside
a file as a runtime error of its own. The engine test of loaded modules mutates register operands
and frames out of range and expects a load error, and the VM tests run with the race detector and
pointer checks in both builds. A long-tier engine test mutates the Flow bodies of compiled grammars
with a fixed seed, parses the mutants that a load accepts on both VMs, and rejects any access
outside a register file, which the reference build reports.

## Evidence and Implementation

Record [181](../logs/181-unchecked-vm-register-access.md) reports the bounds checks that the
interpreter keeps with and without the mechanism.

Source owners: the decoder and the interpreter of `internal/runtime/vm`, and the Flow body checks of
`pkg/bytecode`.

Related mechanisms: [G270](G270-fused-vm-instructions.md).

[Optimization Catalog](../README.md)
