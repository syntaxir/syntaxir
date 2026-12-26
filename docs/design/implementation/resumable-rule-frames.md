# Resumable Rule Frames

A generated TypeScript parser runs each function that may suspend as a resumable frame: an object that holds the
function's parameters, the locals it still needs after a suspension and a state number that says where it resumes,
and a step function that runs the frame from that state to its next suspension or its end. The parser keeps the
frames of a deep nesting and of a stream on a stack of its own on the heap, so neither grows the host stack, and the
memory count charges each frame at its size. This page explains how the printer lowers a function of the Exec IR to a
frame class and a step function.

## Design and Invariants

**Which functions are frames.** A function may suspend when it demands input of a stream or calls a function that may
suspend. These are the rule bodies, outlined nodes and Operators lines of the cycles of the rule call graph, which a
parse runs on the heap past a fixed nesting
([heap-stack rule calls](../../optimizations/mechanisms/G350-heap-stack-rule-calls.md)), every rule body of a stream,
and the functions of the call protocol that reach them: the call of a rule, with its observed and Document forms, its
invocation in a frame and without one, the growth of a left-recursion seed, the memo calls and the levels of an
Operators Rule. Every one of them is a function of the Exec IR: the bodies come from the lowered grammar, the protocol
from the compositions of the library, including the forms of observed parses and Documents, and the rule-specific
functions from templates of those compositions. One lowering turns each of them into a frame class and a step
function. A function that cannot suspend stays an ordinary host function. The top of a stream, which waits at the end
of the input until it ends, is a demand of the driver itself.

**Normalization.** Before the lowering, every suspending call becomes a statement of its own that assigns at most one
local, without changing the order in which the function reads and writes any state:

- A suspending call inside an expression is moved into a statement before it, and each operand that the expression
  evaluates before the call is first taken into a temporary, so that it is read where it was read.
- A suspending call on the right of a short-circuit operator, or in one branch of a choice, becomes a branch whose
  arm makes the call.
- A loop whose condition suspends evaluates the condition at the top of every iteration, the one after a skip to the
  next iteration included. A suspending initialization runs once before the loop, and a suspending step runs after
  every iteration, also after a skip to the next.

A demand of input becomes a statement that asks how many units the input lacks and suspends while it lacks some.

**Control flow.** The lowering builds a control-flow graph over the structured IR and splits only the statements that
contain a suspension. A statement that contains none stays one structured item of the graph, printed as structured
code, whatever loops and blocks it holds. A block, loop or conditional that contains a suspension becomes basic
blocks: a loop a header with its condition, its body, a step block and the block after it; a conditional a branch to
two blocks and a join; a labeled block the block after it. Each basic block that a jump reaches has a state of its
own: the entry, every loop header, step block and join, and the target of every jump out of a structured item into a
split statement. A jump prints as setting the state and going on with the dispatch, which leaves a structured item from
any depth. Each suspension ends its block, and the code after it begins a resume state of its own, which reloads the
frame and then falls into the block after the suspension.

**Liveness.** A backward dataflow over the graph gives the locals live after each suspension. A structured item is one
node with an exit for its end and one for each jump and each return in it. Its uses are every local it reads before
assigning it on every path, and it kills only what it assigns on every path to an exit; an assignment on some paths
kills nothing. A local live after some suspension is a field of the frame; every other local is a local of the step
function, valid from its assignment to the next suspension. Every parameter is a field: the caller makes the frame
with the arguments and returns to the driver, and the entry state runs only when the driver steps the new frame. The
parts of a saved mark (position, environment, trail length, recovered count) are separate locals, so only the parts read
after a suspension become fields.

**Frame layout and resume.** Each lowered function has a frame class whose constructor sets the state, the parameters
and every other field in one fixed order, so the frames of a function share one object shape. The step function is a
method of the class: a dispatch loop around a switch on the state. The step function's locals live only for one call
of it, and the frame's fields are its storage across calls: the entry state loads the parameters, a resume state loads
the fields live after its suspension and takes the callee's result from the parser's result register, and a
suspension stores the locals live after it. A state that is only the target of a jump loads nothing, since the jump
comes from the same call of the step function. The step function answers in one of three ways: done, with the
result in the result register; a call, after it pushed the callee's frame; or the number of input units that a stream
lacks. Every return of the function, inside a structured item or not, prints as the done answer.

A suspension whose resume state only returns the callee's result, with no field read after it and no cleanup pending,
is a tail call: the frame replaces itself by the callee's on the stack, so a function that only forwards a result
holds no frame while its callee runs.

**The driver.** One loop runs the frames: it steps the top frame, pops it when it is done and steps the frame below,
and steps the callee next after a call. A batch parse that passes the fixed nesting runs the driver from its host call,
and a stream runs the driver for the whole parse and hands each demand to the feed that resumes it.

**Cleanup that runs however its body ends.** A function of the library can end with a statement whose cleanup runs
however its body ends; the Document call uses one to restore the enclosing call's examined input. Its body is lowered
to the states of a nested dispatch inside a host exception handler that runs the cleanup and rethrows, so an exception
raised while the body runs runs the cleanup once. A suspension in the body leaves the handler by returning, which runs
no cleanup. Every edge that leaves the body runs the cleanup first, a return after the values it returns have been
computed. When an exception ends a frame above, the driver unwinds the frames below it in order: a frame suspended in
such a body runs its cleanup, and the others are dropped, so each cleanup runs once and in the order nested host calls
would run them. The cleanup reads only locals assigned before its statement, which liveness keeps in the fields of
every suspension in the body.

**Undo, Documents and growths.** These need no mechanism of their own. The marks that an undo restores after a failed
call (position, recovered errors, inserted tokens), the examined input that a Document call restores and the locals of
a growth loop, such as its rule, binding level and the marks of its steps, are locals that are live after the
suspension, and so are fields. The state of a growth itself is in the growth record that the parser holds.

**Frame size.** A frame is a host object with one slot for the state and one for each field. The printer emits the size
of each frame class as a constant, by the size model of the other objects of the parse: a header and one reference per
slot. The model is the size the host takes for an object whose fields are in the object, which holds while a class has
fewer fields than the host's limit of fields in an object's shape (about a thousand in V8); a frame with more fields
than a fixed bound well below that keeps the rest in one array that it owns, charged at its length. A field holds a
small integer or a reference: positions and counts are below 2^31 by the input limit, and the values a field refers to,
such as nodes, are outside the frame's size and counted as the values of the parse are. The count charges a frame when the driver pushes it and returns it when the driver pops it, and one
reference for each entry of the driver's stack, by its length and not its capacity, so the frames of a nesting are a
working stack that counts by the peak the count observes, as the parser's other working stacks do. The host stack of a
parse holds a number of frames that does not depend on the nesting and is not counted.

**Bytes per level.** A level of a deep nesting holds the frames of the suspending functions active on it: the call
protocol of the rule call, the rule body and the outlined nodes between them, less the frames that tail calls replace,
each of the size above, and the values the level has built so far. The default memory limit is the larger of 64 MiB
and 1024 bytes per unit of input (of the whole input for a batch parse or a Document, of the furthest demanded position
for a stream), so the floor holds every nesting of a small input, and a larger input nests to the depth limit within the
default when each level takes fewer than 1024 bytes for each unit of input that the level spans.

## Scope

Generated TypeScript: parsers with and without limit controls, types, observability, Documents and streams, and the
tables of the insertion program.

## Why It Is a Design

A resumable function needs a form that keeps its state between suspensions. A host generator is the other form: it
keeps every local of the function, live or not, in a register file of its own, and a call protocol of nested
generators adds such an object for each function of the protocol at every level. A parser without frames would be a
different representation of the same mechanism, not a slower form of it, so there is nothing a control could switch
off; the heap-stack mechanism keeps its own control. The parity tests run the corpora of the heap-stack tests with every
body on the heap stack and compare values, errors and units with the recursive form.

## Evidence

Packages: `internal/backend/codegen/typescript/print` (the lowering, the frame classes and the step functions) and the
TypeScript runtime library, `internal/backend/codegen/typescript/lib` (the driver).

Related: [TypeScript printing](typescript-printing.md),
[heap-stack rule calls](../../optimizations/mechanisms/G350-heap-stack-rule-calls.md).
