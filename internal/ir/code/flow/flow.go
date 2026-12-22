// Package flow is the Flow dialect of Code IR (design 062): grammar code with explicit parser state
// and structured control, one function per rule variant, from which the host-language backends print
// code after execlower converts it to the Exec stage.
//
// A function at the Flow stage is a code.Func with Flow attributes (Attrs) in a module that NewModule
// makes. Its locals are the saved state of backtracking points, capture values, intermediate values
// and flags; its control is the base's structured control: a Block has a label, and an Exit to it
// continues after the block; a Loop repeats its body until a Break leaves it, and a Continue starts
// its next iteration; an If branches. The calls are of the operations of the dialect (ops.go), which
// mirror the runtime's helpers: reading and moving the position, matching terminals, recording
// expectations, calling rules, building values, evaluating action expressions and counting compute units.
//
// A function is local or framed. The body of a local function, a whole rule, succeeds by running to
// the end of the block labeled Attrs.Fail, with the rule's value in the Result variable, and fails by
// an Exit to that label; its captures are variables. A framed function matches an expression whose
// captures the runtime keeps in a frame (the body of a left-recursion leader or of a rule that
// recovers, or a line of an Operators Rule): it returns its value and true, or the null value and
// false, and the runtime owns the frame, the rule's value and its finish. Statements after an Exit,
// up to the end of a block that is exited to or of a loop, are unreachable; the lowering keeps them,
// and a printer leaves out what is unreachable. VerifyModule checks the invariants of a function.
package flow

// ScanHotSpan is the number of characters that a walk of a scan site matches before it looks up
// stride records (scanReach); the runtimes and the engine use the same number.
const ScanHotSpan = 16

// ScanStride is the distance, in position units, of the stride positions at whose crossings a walk
// of a hot scan site looks up and makes records; the runtimes and the engine use the same number.
const ScanStride = 16

// ScanCommitSpan is the most characters that a scan that is a commit site matches between two of its
// commit points, once it has reached its minimum and, at a hot scan site, ScanHotSpan characters: the
// length of the chunks at whose ends it commits, which bounds the input that a reader parse keeps
// while the scan runs.
const ScanCommitSpan = 1024
