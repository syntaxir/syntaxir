<!-- generated:facts -->
# G260: Ordinary VM Modules

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: The parses of the VMs outside Documents that observe no rule call
- **Every parser of**: recursive VM, iterative VM

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `ordinary-modules` | setting (backend) | on | speed on, memory on, size on | adopted (speed, memory, size) | recursive VM, iterative VM | [174](../logs/174-the-ordinary-modules-setting.md) |
<!-- /generated:facts -->

A parse outside Documents that observes no rule call never resumes the run of a repetition and never
records how far it examined the input, so the VM module that it runs need not hold the instructions
that do. Without them, every repetition of an ordinary parse runs only its own walk.

## Mechanism and Invariants

A program compiled from a grammar has two VM modules, each built on first use. The module of the
parses of the inlined family, the parses outside Documents that observe no rule call, is lowered as the
Node table of a generated Go parser without Documents: its functions neither record the examined
input nor resume runs, and its guards are taken by every parse that runs it. The module of the
call-preserving family, Documents and traced or profiled parses, is lowered for Documents, as
before. Both come from one Core IR and one plan under the same settings, so they charge the same
units, number the same expectations and make the same errors; they differ only in the operations
that the parses of the other family never take. Each VM program runs the module of its family. A
compiled grammar holds one of them: parse mode the ordinary module, document mode the Document
module, and the recognize mode the recognizer's ordinary module.

The Document module is marked as lowered for Documents (the Documents item of the module format)
and the ordinary module is not. The parses of the call-preserving family run only a marked module:
the engine refuses to prepare a VM of that family on an unmarked module, and the loader refuses a
document-mode file whose module or insertion module is unmarked. The parses of the inlined family
run either.

## Scope

The recursive and the iterative VM, on programs compiled from a grammar and on compiled grammars in
parse and recognize mode. Documents and traced or profiled parses run the module lowered for
Documents. The closure backend tests once per walk of a repetition whether it resumes a run, and
the generated parsers lower their ordinary tables without Documents already, so neither changes.

## Controls and Measurements

With the setting off, the ordinary module is lowered for Documents too, and every parse of a VM runs
the instructions of resumed runs and of the examined input; the ordinary module is then marked,
and the program builds no second module: Documents run the ordinary module.
The witnesses compare what both builds parse, recognize and charge.

## Evidence and Implementation

Record [174](../logs/174-the-ordinary-modules-setting.md) decides the state and reports the
instructions per byte with the setting on and off.

Source owners: the VM target of the compiler driver (the decision and the lowering options), the
checked program of the driver (the two modules) and the engine (the module of each family).

Related mechanisms: [A100](A100-document-vm-value-stack.md).

[Optimization Catalog](../README.md)
