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
becomes a trap. Every immediate is decoded, into the instruction or, where it does not fit (the terms of a guard
through trivia, the shape of a value, the counts of a resumed repetition), into a table of the program that the
instruction indexes, so that running an instruction asserts no type. An immediate held in the instruction fits its 32
bits: a loaded module bounds it by a table or by its instructions, and the decoder stops on one that does not fit
rather than truncate it. The decoded instruction keeps the instruction of the module for its position in
diagnostics. Jump targets are indexes of decoded instructions.

**Fused instructions.** After decoding, the first instruction of a frequent run of two to four instructions becomes one
operation that does the work of the whole run ([fused VM
instructions](../../optimizations/mechanisms/G270-fused-vm-instructions.md)). The other instructions of the run stay in
place, so a jump into the run runs them one by one, and the fused operation reads their operands and targets there.

**Register access.** The interpreters read and write the slots of the banks without bounds checks ([unchecked VM
register access](../../optimizations/mechanisms/G280-unchecked-vm-register-access.md)). The load keeps every register
operand of a body within its frame and checks that a register holds the type that each instruction reads from it
([Load-Time Validation](../../../spec/bytecode/README.md#load-time-validation)). The decoder numbers the slots of
each bank from zero up to the bank's count for the body, and a run of the body takes that many slots of the bank
before its first instruction.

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
first uses it, sized for the body that takes it: it holds the slots of that body or as many slots as fit in 4 KiB
(`MinRegChunkBytes` divided by the size of a slot, rounded down), whichever is more, so it holds at most 4 KiB or
the slots of the largest body of the program in the bank, whichever is more. A file that does not fit above the
files in use, because the calls nest deeper or the body is larger, takes a new chunk, which the end of the parse
lets go. A Document keeps the first chunks between parses ([Document VM value
stack](../../optimizations/mechanisms/A100-document-vm-value-stack.md)).

Decoding changes no result: the units, the errors and the expectations of a parse are those of the Flow function, as
on every backend. The memory count of a parse holds each bank as a working stack, at the most slots that the running
bodies had in use in it at once ([Memory Limit](../../../spec/runtime/parsing.md#memory-limit)), whatever chunks hold
them; counts depend on the backend. A bank records its high-water mark where it moves to another chunk or clears one,
and within a chunk by the extent of the files that it keeps for the clear, so a call that stays in a chunk pays nothing
for the count.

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
