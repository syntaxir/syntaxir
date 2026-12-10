<!-- generated:facts -->
# G370: Pooled VM Frames Reset by Use

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Pooled frames of the Flow bodies of the iterative VM
- **Every parser of**: iterative VM

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `sxir_reference_vm_frame_reset` | reference build tag | — | — | — | iterative VM | [195](../logs/195-pooled-frames-reset-by-use.md) |
<!-- /generated:facts -->

The iterative VM keeps the frames that run Flow bodies in a pool, so that pushing a frame does not
allocate. A frame holds the file of every bank of registers, the tops it saved, the state of a plain
call and the position of its run, and was cleared whole twice per run: when the frame was released
to the pool and when a run took it, although a run sets the files of the few banks its body uses.

## Mechanism and Invariants

A frame of the pool is zero. A run that takes a frame sets its rule, its body and whether it runs
committed, and the files and saved tops of the banks the body uses. When the frame is released, it
clears what the run set: the files and saved tops of the banks the body uses, the state of a plain
call when the run was one, and the scalar fields of the run. That returns the frame to zero:

- The banks a run takes files from are those its body uses (G320), and the run sets no file of
  another bank, so every other file is still the empty one of the pool.
- The state of a plain call is set only when the run is a plain call.

So a run never sees the file, result or call state of an earlier run of the frame, as with the full
clear, and the pool keeps no registers or results of a finished run alive.

## Scope

Every frame of a Flow body on the iterative VM. The recursive VM keeps the state of a run in a local
variable of the Go call, and no other backend has register files.

## Controls and Measurements

The reference build tag clears the whole frame when it is released and when a run takes it. At each
release it also checks that clearing what the run set would have left the frame zero, and stops with
an internal error otherwise, so that the tests and the witnesses of that build check the invariant
on every frame they release. The unit tests release frames of bodies over every bank in both builds,
and include a mutant release that misses a bank, which the check catches.

## Evidence and Implementation

Record [195](../logs/195-pooled-frames-reset-by-use.md) reports the bytes a run clears with and
without the mechanism and the checks that pin the invariant.

Source owners: the frames of the iterative model in `internal/runtime/vm`.

Related mechanisms: [G320](G320-used-bank-register-marks.md),
[A030](A030-parser-frame-reuse.md).

[Optimization Catalog](../README.md)
