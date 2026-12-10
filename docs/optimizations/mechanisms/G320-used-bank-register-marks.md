<!-- generated:facts -->
# G320: Used-Bank Register Marks

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Register files of the rule calls of the VMs
- **Every parser of**: recursive VM, iterative VM

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_vm_bank_marks` | reference build tag | — | — | — | recursive VM, iterative VM | [187](../logs/187-used-bank-register-marks.md) |
<!-- /generated:facts -->

Each run of a Flow body takes its register file from the banks of registers, one for each type of
storage, and gives it back when the body ends. Saving and restoring the tops of all ten banks at
every rule call was work at the boundary of each call, although a body uses few banks.

## Mechanism and Invariants

A run saves the top of each bank that its body uses where it takes its file from that bank, and
restores only those tops when the body ends. A bank that the body does not use is at its top
already when the body ends:

- The runs of the bodies nest as the calls do, in both models, and each gives back what it took
  before the run around it ends.
- No body resumes with a run of another body still above it. Recovery, `#missing` insertion,
  resumed repetitions and streams run inside the run of a body, with calls that nest as any call
  does. A parse that stops does so by a panic that leaves every run, and the next parse starts from
  empty banks.

So the registers of a body, their slots and their values are those of the full form, and so are
the results and units of every parse.

## Scope

Every run of a Flow body on the recursive VM and every frame of a Flow body on the iterative VM. No
other backend has register files.

## Controls and Measurements

The reference build tag saves and restores the tops of every bank at each run. At the end of each
run it also checks that the banks the body does not use are at their saved tops, and stops with an
internal error otherwise, so that the tests and the witnesses of that build check the invariant
that the mechanism relies on. The unit tests of the banks run nested bodies over different banks
and across chunks in both builds. They also include a mutant run that gives back less than it took,
which the check catches. In both builds a test checks that the uses of every decoded body of the
grammar corpus name every bank that its instructions reach, with enough slots, and an engine test
shows what each build does when a decoded body misses a bank in its uses or in its mask alone.

## Evidence and Implementation

Record [187](../logs/187-used-bank-register-marks.md) reports the tops that a run saves and
restores with and without the mechanism, and the checks that pin the invariant.

Source owners: the register files of `internal/runtime/vm`, where a run takes its file and gives it
back, and the drivers of both models.

Related mechanisms: [G280](G280-unchecked-vm-register-access.md),
[A030](A030-parser-frame-reuse.md).

[Optimization Catalog](../README.md)
