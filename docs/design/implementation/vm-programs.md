# VM Programs

<!-- former-mechanism A150: Retired: the VMs have no operand stack and no position cells; a position is an integer in a register of a typed bank -->
<!-- former-mechanism M070: Literal strings as runes and bytes and the decoded immediates are what the interpreter and the shared literal matcher read; a VM without them would need another representation of its programs -->
<!-- former-mechanism M110: Retired: the VMs have no stack of choice and repetition entries; a mark of the parser state is a value in a register -->

The recursive and the iterative VM run the Flow bodies of a bytecode module ([Flow
Bodies](../../../spec/bytecode/README.md#flow-bodies)). They run neither the module's instructions as loaded nor values
of an interface type: when the program is built, each body is decoded once into the form its interpreter reads, and
each register is kept in storage of its type.

## Design and Invariants

**Typed registers.** A loaded body is well typed ([Register Types](../../../spec/bytecode/README.md#register-types)):
at each instruction a register holds a value of one type, which the load checks for every path. The decoder gives a register a slot in the bank of each type that it holds somewhere in the body: integers, bools
and characters share the bank of words, and nodes, value lists, texts, marks, expectation marks, expectation lists,
capture frames, errors and runs have a bank each. A register that holds a position at one instruction and a node at
another has a slot in both banks. A write of the null value clears every slot of its register, so that a later read
as any type finds the zero of that type. Each bank has one sink slot for the discarded destinations of the body.

**Decoded instructions.** Each instruction names the slots it reads and writes. A polymorphic operation (`CONST`,
`MOVE`, `EQ`, `NE`, `LT`, `LE`) becomes the operation of the bank of its types, and an instruction no path reaches
becomes a trap. The immediates that run on every evaluation (class, expectation and literal indexes, guard depths,
call targets) are decoded into the instruction; the others are read from the instruction of the module, which the
decoded one keeps for them and for the instruction's position in diagnostics. Jump targets are indexes of decoded
instructions.

**Match data.** The program holds the string table as runes and as bytes, which the literal matcher of the shared
parser state reads ([literal matching](../../optimizations/mechanisms/M030-literal-matching.md)), and the ASCII
membership of each class ([character-class tests](../../optimizations/mechanisms/M020-character-class-tests.md)).
Diagnostics come from the module's strings and classes.

**Register files.** A call takes the slots of its body from the top of each bank it uses and returns them when it
ends, in both models: the recursive VM runs a body until its next call and resumes it after, and the iterative VM
keeps the run in its frame. A bank is a list of chunks that never move, so a file stays where it is while the calls it
makes push theirs and while a stream clears the inactive slots under it. A slot keeps the value of the last file that
used it until a write replaces it; a body reads no register before it writes it ([Load-Time
Validation](../../../spec/bytecode/README.md#load-time-validation)). A bank takes its first chunk when a parse
first uses it, sized for the body that takes it and at least 4 KiB, so it holds at most 4 KiB or the slots of the
largest body of the program in the bank, whichever is more. A file that does not fit above the files in use, because
the calls nest deeper or the body is larger, takes a new chunk, which the end of the parse lets go. A Document keeps
the first chunks between parses ([Document VM value
stack](../../optimizations/mechanisms/A100-document-vm-value-stack.md)).

**Calls touch only their banks.** Calls end in the reverse order of their starts, so a file is released by its size
alone, which the decoder records for each bank of the body: the file lies below the top of the chunk in use, or it is
the first file of that chunk, and the bank keeps, for each chunk above the first, the top of the chunk below when it
was taken. A call therefore keeps no mark of the banks, and its start and end touch only the banks its body uses. A
parse that a fault ends leaves its files pushed, and the end of the parse drops them with the chunks above the first.

**Runs of the iterative VM.** The iterative VM keeps the run of each Flow body on a stack of runs of its own, in
chunks that never move, beside the stack of its other frames, where a run takes an empty element. A run stays where it
is while the primitives its body calls run nested iterations, so the run is resumed in place; its start writes only
the fields it sets, its end clears only its result, and its slot keeps the rest until the next run at that depth or a
stream commit clears it. The first chunk holds 8 runs and each next one twice as many, up to 128; the memory count
holds each chunk with two slots of the frame stack for each of its runs.

Decoding changes no result: the units, the errors and the expectations of a parse are those of the Flow function, as
on every backend. The memory count of a parse holds the chunks of the banks it takes into use, as working stacks by
their capacity ([Memory Limit](../../../spec/runtime/parsing.md#memory-limit)); counts depend on the backend. A small
parse on a VM counts at least 4 KiB for each bank its bodies use, up to about 40 KiB for the ten banks, however short
its input.

## Scope

The recursive and the iterative VM of `internal/runtime/vm`, for every parse kind. The closure engine and the generated
parsers keep their values in variables of their host language, typed by the same analysis where they have types.

## Why It Is a Design

A VM that kept its registers as values of an interface type would box every integer it writes, a position on almost
every instruction. That is a different representation of the program, not the plain form of a construct, and no other
mechanism has its typed form as an option. [Record 080](../records/080-optimization-management.md) counts a
representation of data in a backend as an implementation design even when an older representation existed, so the banks
have no control. The literal matcher of the parser state takes runes and bytes, so a VM without them would convert each
literal on each match. A150 and M110 named techniques of earlier VMs, an operand stack whose positions were boxed in
chunks and a stack of choice entries, which the register VMs no longer have.

## Evidence

When the VMs ran Flow bodies over registers of an interface type, a parse of the JSON workload (256 KiB, in byte
positions) allocated 670,630 objects on the recursive VM; with typed registers it allocates 996, and a recognition
568,668 and 975. These are allocation counts, which every run of a commit reproduces ([deterministic
metrics](../../performance.md#deterministic-metrics)).

Record 016 measured the position chunks of the operand stack (VM JSON allocations from about 32,000 to 1,900), record
033 the compact entries of the earlier VMs (entries from 112 to 56 bytes, 1 to 5% faster parses), and records 017 and
032 the consumers of the match data.

Evidence records: [016](../../optimizations/logs/016-start-positions-and-lambdas-from-chunks-in-the-vms.md),
[017](../../optimizations/logs/017-ascii-bitmaps-for-character-classes-in-the-vms.md),
[032](../../optimizations/logs/032-matching-literals-against-loaded-input-in-one-loop.md),
[033](../../optimizations/logs/033-smaller-vm-entries.md).

Packages: `internal/runtime/vm` (the decoder, the banks and the interpreters) and `pkg/bytecode` (the check of the
register types).
