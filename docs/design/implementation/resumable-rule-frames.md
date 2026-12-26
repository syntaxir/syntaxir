# Resumable Rule Frames

A generated TypeScript parser runs a rule body that may suspend as a resumable frame: a small object that holds the
locals the body still needs and a state number that says where it resumes, and a step function of the body that runs
from that state to the next suspension. The parser keeps the frames of a deep nesting and of a stream on a stack of its
own on the heap, so neither grows the host stack, and the memory count charges each frame at its exact size. This page
explains how the printer lowers a function of the Exec IR to a step function and a frame layout.

## Design and Invariants

**Where frames are used.** The functions that may suspend are the rule bodies, outlined nodes and Operators lines of
the cycles of the rule call graph, which a parse runs on the heap past a fixed nesting
([heap-stack rule calls](../../optimizations/mechanisms/G350-heap-stack-rule-calls.md)), every rule body of a stream,
whose reads may demand input, and the functions of the call protocol that reach them: the call of a rule, its
invocation in a frame and without one, the growth of a left-recursion seed, the Document and memo calls, and the levels
of an Operators Rule. Each of them is printed from Exec IR, the protocol from the compositions of the library and the
bodies from the lowered grammar, so one lowering serves both. A function that cannot suspend stays an ordinary host
function.

**Suspension points.** A function suspends at two kinds of statements: a call of a function that may suspend, and a
demand of input of a stream (`runtime.inputDemand`). Before lowering, each suspension point is normalized to a
statement of its own that assigns at most one local: a suspending call that is part of an expression, the initializer
of an `if` or the condition of a loop is hoisted before it, with its arguments evaluated in their order into locals,
and a conditional suspension (a call that suspends on one branch of a choice) becomes an `if` statement with the
suspension in one branch. The normalization keeps the order of every read and write of the parser state, so the
function computes what it computed before.

**Control flow.** The lowering builds a control-flow graph over the structured IR, splitting only the statements that
contain a suspension point. A statement that contains none, however deep its own loops and blocks, stays one
structured item and prints as the printer prints it today. A block, loop or `if` that contains a suspension point
becomes basic blocks: a loop becomes a header with its condition, its body and a back edge, an `if` a branch to two
blocks, a labeled block the block after it, and an `exit`, `break` or `continue` to a split statement an edge to the
block it names. A jump from inside a structured item to a split statement prints as setting the state and continuing
the dispatch loop, which leaves the item from any depth. Each suspension point ends a basic block; the block after it
is a resume point and has a state number. State 0 is the entry.

**Liveness.** A backward dataflow over the graph gives the locals live after each suspension point, apart from the
local the suspension assigns. A local live after some suspension point is a field of the frame; every other local is a
local of the step function, declared once at its top, and is valid only between two suspensions. A parameter is a
field only if it is live after a suspension point. The parts of a saved mark (position, environment, trail length,
recovered count) are separate locals, so only the parts that are read after a suspension become fields.

**Frame layout and resume.** Each lowered function has its own frame class, whose constructor sets the state and every
field in one fixed order, so all its frames share one object shape and hold their fields in the object. The step
function is a method of the class: a dispatch loop around a switch on the state, with a case for the entry and for
each resume point. A case reads the fields it needs into the step function's locals, runs to the next suspension, saves
the live locals, sets the next state and returns. The step function returns one of three answers: done, with the
function's result in the parser's result register; a call, after it pushed the frame of the callee; or the number of
input units a stream lacks. At a resume point after a call, the case takes the callee's result from the result
register. A demand re-evaluates what the input lacks each time it resumes, as the loop of the demand does in a batch
form, so it saves no local of its own.

**The driver.** One loop runs the frames: it steps the top frame, pops it when it is done, and steps the frame below
with the result; a call pushes the callee, which runs next. A batch parse that passes the fixed nesting runs the
driver from its host call, and a stream runs the driver for the whole parse and hands a demand out to the feed that
resumes it. The functions of the call protocol of an observed or Document parse have their own frame classes, chosen
by the parser that runs the call, so an observed parse wraps a call by pushing its own frame and needs no frame that
only forwards a result.

**Protected cleanup.** A `Protect` statement (the Document call's restoring of the enclosing call's examined input)
runs its cleanup however its body ends. Its body is lowered to the cases of a nested dispatch that runs inside a
host `try` whose handler runs the cleanup and rethrows, so an exception raised while its body runs runs the cleanup
once. A suspension inside the body leaves the `try` by returning, which runs no cleanup. Every edge that leaves the
body, a return included, runs the cleanup after the values of the return are computed. When an exception ends a frame
above, the driver unwinds the frames below it in order: a frame whose state lies in a protected body runs the cleanup
of that state, and the others are dropped, so each cleanup runs once, in the order nested host calls would run them.
The cleanup reads only locals declared before the `Protect`, which are therefore live at every suspension in its body
and are fields.

**Undo, Documents and growths.** These need no mechanism of their own: they are statements of the IR, and their state
is in locals and in the parser. The marks that an undo restores after a failed call (position, recovered errors,
inserted tokens) are locals saved before the call and live after it, and so are fields. A Document call keeps the
examined input of the enclosing call in two locals that its cleanup reads. A growth of a left-recursion seed is a loop
around a suspending invocation of the rule's body; its state is the growth record that the parser holds, and the loop
resumes at the case after the invocation with the record and the rule in fields.

**The memory count.** A frame is a heap object of the host with a fixed number of fields: its state and the fields of
liveness. Its size is the size the memory count charges for an object of that many fields, the same size model as the
other objects of the parse, and the printer emits it as a constant of the frame class. The count charges a frame when
the driver pushes it and returns it when the driver pops it, and charges each slot of the driver's stack as one
reference, so the frames of a nesting are a working stack and count by the peak the count observes, as the parser's
other working stacks do. The host stack of a parse is not counted, as on the other backends; it holds a number of
frames that does not depend on the nesting. The default memory limit grants a fixed number of bytes for each unit of
input that a parse reads or a stream demands, so a nesting level fits it when its frames and values take fewer bytes
than the input of the level grants; a grammar whose levels take more stops at the memory limit before the depth limit,
which the specification allows for a backend whose calls take more memory per level.

## Scope

Generated TypeScript: parsers with and without limit controls, types, observability, Documents and streams, and the
tables of the insertion program. The engine and generated Go nest calls on the host stack and bound them by the depth
limit.

## Why It Is a Design

A resumable function needs some form that keeps its state between suspensions. A host generator is the other form: it
keeps every local of the function, live or not, in a register file of its own, and a call protocol of nested
generators adds one such object for each function of the protocol at every level, so a deep stream at the default
memory limit could not reach the depth limit. A parser without frames would be a different representation of the same
mechanism, not a slower form of it, so there is nothing a control could switch off; the heap-stack mechanism keeps its
own control. The parity tests run the corpora of the heap-stack tests with every body on the heap stack and compare
values, errors and units with the recursive form.

## Evidence

The bytes per nesting level of the frames, measured from heap snapshots of a stream and a batch parse of nested input,
and the count that the parser charges for them, are recorded with the change that introduces them.

Packages: `internal/backend/codegen/typescript/print` (the lowering, the frame classes and the step functions) and the
TypeScript runtime library, `internal/backend/codegen/typescript/lib` (the driver).

Related: [TypeScript printing](typescript-printing.md),
[heap-stack rule calls](../../optimizations/mechanisms/G350-heap-stack-rule-calls.md).
