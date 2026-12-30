# Operations

A function at the Flow stage is Code IR: its structure (blocks, loops, branches, exits, breaks, continues and
assignments) and the arithmetic and logic of its conditions are the base's ([Code IR](../code-ir/README.md)), and
every other step is a call of one of the operations below, which act on the state of a parse. An operation names its
dynamic operands, which are arguments of the call, and its results; its static data (a literal, a class, a rule, a
site) is the immediate of the call, of the kind the Immediate column names. A variadic operation repeats its last
operand zero or more times. The calls that read or write the position and the cut flag use the registers `$pos` and
`$cut` instead; the environment and the current frame are reached through `flow.env`, `flow.setEnv`, `flow.frame` and
`flow.setFrame`.

The contract of each operation is that of its declaration in the Flow dialect, which the verifier, the conversion to
the Exec stage and the backends rely on.

A function lowered with logical units counts [compute units](../runtime/parsing.md#compute-units): each operation counts
the logical events that it makes, such as the input a terminal advances over, a call with its key, a syntax error built
or a suffix copy, and nothing else.

| Operation | Operands | Results | Immediate | Contract |
|:--|:--|:--|:--|:--|
| `flow.step` |  |  |  | The step of an iteration. It counts nothing, since the step of an iteration is no event of the [compute units](../runtime/parsing.md#compute-units), and checks their counter, which a target whose counter checks itself at each event may leave out. It is the step of the loop whose body holds it, once per iteration, and an iteration that goes on to the next step has advanced the position, so each step of a loop finds the position past the one of the loop's last step; a target that runs code it did not make itself, as the bytecode machines do, requires it and ends the parse with an error of invalid code otherwise ([Flow Bodies](../bytecode/README.md#flow-bodies)). |
| `flow.silent` |  |  | `silence` | Adds Delta to the silent depth, inside which expectations are not recorded. For a lookahead (Site is not 0) it begins the lookahead of the site after it enters the depth, or ends it, whose body matched if Ok, before it leaves. The end of a lookahead in a context of left recursion whose body read a seed stores its outcome with its dependencies in the context's table, and charges for them as ctx.keep does (spec/exec-ir/operations.md). |
| `flow.peek` |  | rune, int, bool |  | Returns the code point at the position, its size in code units of the input's encoding and whether there is one, without consuming it. In a Document parse the read records how far the parse examined the input. It counts no [compute unit](../runtime/parsing.md#compute-units): examining input without advancing is no event. |
| `flow.advance` | n int |  |  | Moves the position forward over the character of n code units of the input's encoding at it, the size that `flow.peek` returned. In a function lowered with logical units it counts the units of the character in the position unit, the input that a terminal advances over ([compute units](../runtime/parsing.md#compute-units)): 1 in code points, n in bytes. |
| `flow.advanceLit` |  |  | `lit` | Moves the position past the literal, which `flow.hasLit` found at it: by the length of the literal in the input's encoding. In a function lowered with logical units it counts the length of the literal in the position unit ([compute units](../runtime/parsing.md#compute-units)). |
| `flow.expect` | at int |  | `expectation` | Records the expectation at the position at, unless the silent depth is positive. |
| `flow.observeSkip` |  |  | `observedskip` | Reports to the observation of the parse that the guard of a choice skips the alternative, which begins with the rule call that the immediate names. |
| `flow.skippedCalls` |  |  | `skippedcalls` | Makes the effects of the calls that the alternative a guard skips would make, as the evaluation of the alternative makes them: the seen mark and policy counts of each memoized call, and the failure entry that a call stores when its memoization is not deferred, with the expectation of the terminal and, in an observed parse, the end of the input that the terminal examines to fail, which is that of every one of the calls; in a lowering with logical compute units also one unit for each call and the units of the key of each memoized rule, and it checks the counter. A call that a stored entry answers ends the calls, as it ends the evaluation. Every lowering makes the call where the skip passes over a call: a failure that the skip did not store would answer no later call, which would then nest, so the nesting limit could end a parse that the evaluation lets succeed. |
| `flow.skipUnits` | n int, from int |  |  | Counts the units of the events of an alternative that a guard through trivia skips, as its evaluation counts them: n, one for each call on the way, and the position units of the run of the trivia, the input from the position from to the current position, none of them of a memoized rule, and checks the counter. Only a lowering with logical units makes the call ([Compute Units](../runtime/parsing.md#compute-units)). |
| `flow.inDocument` |  | bool |  | Reports that the parse is a Document's. A guard whose skip passes over a call of a rule that a Document memoizes skips only outside Documents: a Document parse evaluates the alternative, where the memo records how far each entry examined the input and what later parses reuse ([Reuse](../runtime/documents.md#reuse)). It counts no event and charges nothing. |
| `flow.untrackedInPlace` |  | bool |  | Reports that the parse reads its whole input in place and does not track the input it examines: neither a stream nor a Document or observed parse. There a literal that `flow.hasLit` does not find at the position and that has no U+FFFD, which an invalid byte of the input decodes to, does not match, and `flow.matchLit` of it only records its expectation. It counts no event and charges nothing. |
| `flow.restore` | pos int, rec int |  |  | Moves the position back to pos and drops the recovered errors after the first rec. |
| `flow.mergeExpected` | far int, exps expids |  |  | Merges the expectations exps, recorded at far, into the enclosing expectation scope. |
| `flow.mergeRenamed` | far int, exps expids |  | `expid` | Merges the expectations exps, recorded at far, into the enclosing scope, renamed to the expectation of the immediate (@diagnostic). |
| `flow.pushKid` | x value |  |  | Pushes x on the stack of gathered values. |
| `flow.dropKids` | base int |  |  | Truncates the stack of gathered values to base. |
| `flow.streamStart` |  |  |  | Begins the stream of a stream parse: the repetition that delivers its elements is about to run. |
| `flow.skipBegin` |  |  | `site` | Begins a walk of the skip-run site at the position: the iterations that follow are its visits, until flow.skipEnd. |
| `flow.runBegin` |  |  | `runwalk` | Begins a walk of the hot run site at the position, as flow.skipBegin does for a skip-run site, until flow.skipEnd or flow.skipKids. With Build its iterations have values, which flow.skipValue adds and flow.skipKids gathers in a list; with KeyEnv its records are kept for the position and the values of the variables of the site's key, otherwise for the position alone. |
| `flow.skipVisit` |  |  |  | Ends the iteration of the walk before, if any, and begins one at the position; in a recording walk it keeps the expectations of the iteration before and reads the key of the walk. |
| `flow.skipValue` | x value |  |  | Adds the value x of the iteration that matched to the walk begun with Build; the records of the walk share it. |
| `flow.skipEnd` |  |  |  | Ends the iteration of the walk before, if any, ends the walk and records the rest of it from each position it visited while recording. A walk begun with Build drops the values it holds, which charges nothing, and copies the elements of the record it took where it cannot share them, a unit for each ([Run Sites](../runtime/parsing.md#run-sites)). |
| `flow.runWalked` | start int |  | `site` | Ends the walk of the run site that was not hot, which began at start: a walk that began below the furthest position that the walks of the site passed, and walked RunHotSpan or more of the input below it, turns the site hot. A walk shorter than RunHotSpan changes nothing. Noting the end of a walk at a site that is not hot is free ([Run Sites](../runtime/parsing.md#run-sites)). |
| `flow.scanEnd` | start int, count int |  | `site` | Ends a walk of the scan site that began at start and matched count characters, at least ScanHotSpan, and leaves no elements: it builds no value, or it matched fewer characters than the minimum of its repetition, and its record then has none. Unless the walk took the rest from a record, it records itself at a hot site, which charges a unit for the record, or notes that it walked at a site that is not hot, which is free ([Scan Sites](../runtime/parsing.md#scan-sites)). |
| `flow.emitStream` | x value |  |  | Delivers the committed element x (nil for a value-free repetition) to the callback of a stream parse, which has consumed the input up to the position. |
| `flow.checkpointOn` |  | bool |  | Reports that the invocation records the checkpoint of each commit point of its `#stream` repetition: the strict pass of a parse with recovery enabled, at the top call of its start rule ([Recovery in a Stream](../runtime/streaming.md#recovery-in-a-stream)). It counts no event and charges nothing. |
| `flow.resumeTop` |  | bool |  | Reports that the invocation resumes from the checkpoint of the strict pass: the recovery pass that follows it, at the top call of its start rule, before its `#stream` repetition has taken the state of the commit point. It counts no event and charges nothing. |
| `flow.checkpointItem` | x value |  |  | Records in the checkpoint x, the value of an item that a sequence on the path to the `#stream` repetition matched before the item on the path, and its end, the position. The call requires that `flow.checkpointOn` holds. In a pass that has released its checkpoint to keep within the memory limit it does nothing. It counts no event and charges nothing. |
| `flow.checkpointSlot` | x value |  |  | Records in the checkpoint x, the value of a capture that the item recorded last made. The call requires that `flow.checkpointOn` holds. In a pass that has released its checkpoint to keep within the memory limit it does nothing. It counts no event and charges nothing. |
| `flow.restoreItem` |  | value |  | Returns the value of the next item that the resume replays, and moves the position to its end. The call requires that `flow.resumeTop` holds. It counts no event and charges nothing. |
| `flow.restoreSlot` |  | value |  | Returns the value of the next capture that the resume replays. The call requires that `flow.resumeTop` holds. It counts no event and charges nothing. |
| `flow.checkpoint` | count int, empty bool, x value, keep bool |  |  | Records the checkpoint of the commit point at the position, the end of the count-th element of the `#stream` repetition, x, which matched the empty string if empty. A parse that does not deliver the elements keeps x when keep holds, for the list of the repetition. A reader parse that keeps input for its recovery pass keeps it from the unit before the commit point. The call requires that `flow.checkpointOn` holds. In a pass that has released its checkpoint to keep within the memory limit it does nothing. It counts no event and charges nothing. |
| `flow.resumeStream` | max int | int, bool |  | Makes the `#stream` repetition take the state of the commit point of the checkpoint, the position and the variable environment (where no variable was rebound there, the initial environment of the running pass), and pushes on the stack of gathered values the elements before it that the strict pass kept. Returns the number of the elements before the commit point, and whether the repetition ended there: at max elements (negative for no bound) or after an empty element. `flow.resumeTop` no longer holds after it. The call requires that it holds. It counts no event and charges nothing. |
| `flow.append` | vals vals, x value | vals | `spread` | Returns the list vals with x appended; with Spread, the children of the tuple node x. |
| `flow.setWhere` |  |  | `chars` | Names the rule whose action runs, for the messages of its errors. |
| `flow.dropCreated` | c ctx |  |  | Drops the values made since the context c began. |
| `flow.unfresh` | x value |  |  | Clears the mark of x if x is a node with the mark `own`. A node without the mark is not written: it can be one that a memo entry or an earlier tree holds. |
| `flow.reset` | m mark |  |  | Returns to the parser state of the mark m: the position and the parts that flow.markState named. Undoing the captures written after m charges nothing, as the composition reset does ([Compositions](../exec-ir/compositions.md)). |
| `flow.setCapture` | x value |  | `slot` | Sets the capture slot of the current frame to x. |
| `flow.clearVals` | f frame |  |  | Sets the values of the frame f to nil. |
| `flow.dropTrail` | m mark |  |  | Drops the trail entries recorded since the mark m. |
| `flow.freeFrame` | f frame |  |  | Returns the frame f to the runtime. |
| `flow.appendError` | x error |  |  | Appends the syntax error x to the recovered errors. |
| `flow.declareNames` |  |  | `names` | Declares the slot names of a frame scope, which framed repetitions name before their element and declare after it. It does nothing to the state. |
| `flow.env` |  | env |  | Returns the variable environment. |
| `flow.setEnv` | e env |  |  | Sets the variable environment to e. |
| `flow.frame` |  | frame |  | Returns the current capture frame. |
| `flow.setFrame` | f frame |  |  | Makes f the current capture frame. |
| `flow.recLen` |  | int |  | Returns the number of recovered errors. |
| `flow.kidsLen` |  | int |  | Returns the height of the stack of gathered values. |
| `flow.streamOn` |  | bool |  | Reports that the invocation delivers the elements of its #stream repetition: a stream parse with a callback, at the top call of its start rule. |
| `flow.skipHit` |  | bool |  | Ends the iteration of the walk before, if any, and reports whether the walk has a record of the position for its key; it then takes the rest of the walk from the record, which moves the position to its end, records the recorded expectations again and binds the variables that the element of a keyed run site binds, and the walk stops. A walk begun with Build takes no record without values. |
| `flow.runHot` |  | bool | `site` | Reports whether the walks of the run site keep records, separately inside and outside lookaheads; a walk of a site that is not hot is an ordinary repetition, which flow.runWalked ends. Testing whether the site is hot is free ([Run Sites](../runtime/parsing.md#run-sites)). |
| `flow.skipKids` |  | vals |  | Ends the walk begun with Build as flow.skipEnd does, and returns the child list of the values of its iterations, then those of the record it took, as flow.kids does for a repetition without records. |
| `flow.scanReach` | start int, count int | int | `site` | For a walk of the scan site that began at start and has matched ScanHotSpan characters, count of them: at a hot site with a record of start it moves the position to the recorded end and returns the recorded count; otherwise it returns count. At a hot site it charges a unit for the lookup and one more for the record that it finds; at a site that is not hot it charges nothing ([Scan Sites](../runtime/parsing.md#scan-sites)). |
| `flow.scanKids` | start int, base int, count int | vals | `site` | Returns the elements of a walk of the scan site that began at start, gathered on the stack from base, which matched count characters: for a walk that reached ScanHotSpan characters it ends the walk as flow.scanEnd does, and the result is the elements of the record that the walk took, if it took one (the stack is dropped to base), or the gathered elements, which the record that it makes shares. It charges a unit for the record that it makes, as `flow.scanEnd` does, and nothing for the elements. |
| `flow.commit` | guard bool (variadic) |  |  | Marks a commit point at the position, the end of an iteration of a commit site or of a chunk of a scan: in a committed frame, without a guard or with one that holds, it lets the parse drop, below the position and except what the anchors keep (`flow.anchor`), the input before the unit before the position, and the memo entries, the first-call sets, the scan records and the skip slots; in a parse with `#missing` insertion it keeps the count of attempted insertions and the insertion records on the path at or after the position, and drops those before it, the records by which a site inserts at most once for an activation at a position, not the inserted values or the recovered errors ([Reader Input](../runtime/parsing.md#reader-input), [Missing Tokens](../runtime/streaming.md#missing-tokens)); elsewhere it does nothing. It changes no result and charges nothing. A guard is the result of `flow.minReached`. |
| `flow.minReached` | x int (variadic) | bool |  | Reports whether each count of the arguments, which come in pairs of a count and its least value, is at least its least value: the counts of the repetitions with a minimum of 2 or more on the path to a commit site or a committed call, and at a hot scan site the count of the walk with the threshold of `flow.scanHot`. |
| `flow.scanHot` |  | int | `site` | Returns the threshold of a walk of the scan site that begins at the position: in a committed frame, ScanHotSpan if the site is hot, so that the walk commits only after it has looked up the record of its start, and 0 if it is not; 0 in a frame that is not committed. A site that builds a value is named by the number of the site after it, as `flow.scanReach` names it. Testing the site is free. |
| `flow.anchor` | start int | int | `keep` | Records start, the start of an expression on a committed path, as an anchor in a committed frame, with the input that the later alternatives of a choice read from it, and returns the number of anchors before it; in a frame that is not committed it records nothing and returns that number. A committed frame has an anchor at its start too. An anchor is held until its expression matches, until an expression around it that goes on after a failure releases it (`flow.unanchor`), or until the call of its frame returns. While it is held, a commit point keeps its position with its line and column, and the memo entries and first-call sets at that position, those stored there after the window passed it included; the anchor of a choice also keeps the input that its later alternatives read ([Reader Input](../runtime/parsing.md#reader-input)). |
| `flow.unanchor` | n int |  |  | Releases, in a committed frame, the anchors recorded after the first n, where n is the result of the `flow.anchor` that the expression began with; in a frame that is not committed it does nothing. |
| `flow.resumeOn` |  | bool |  | Reports that the repetitions resume their runs: the parse is a Document's, outside lookaheads and the evaluation of a skip expression (the silent depth is 0). |
| `flow.resumeStart` |  | run | `resume` | Starts the run of the repetition at the position and returns it, with the record of the run that it takes over, as the composition runStart does ([Repetition Runs](../exec-ir/compositions.md#repetition-runs)). |
| `flow.resumeMore` | r run | bool |  | Reports whether the run r may take another element: no reused element ended it, and it has fewer than its maximum (runMore). |
| `flow.resumeNext` | r run | value, bool |  | Reuses the next element of the run r that the record it took over holds, as the composition runNext does: it replays what evaluating the element did (the position, the examined input, the expectations and the statistics) and returns its value and true, for the caller to keep. It returns false when the repetition evaluates its next element instead. A reused element counts no unit (spec/runtime/parsing.md#compute-units): the call checks the limits, which may end the parse, in place of the step of the iteration that keeps the element. |
| `flow.resumeBegin` | r run |  |  | Starts evaluating an element of the run r, after the step of its iteration: its examined input and its expectations are recorded apart from those of the enclosing call (runBegin). |
| `flow.resumeEnd` | r run, ok bool, x value |  |  | Ends evaluating the element of the run r that flow.resumeBegin started, with its success ok and its value x, before a failed element resets the state: it adds the element's examined input and expectations to those of the enclosing call, and records the element if it matched (runEnd). |
| `flow.resumeFinish` | r run |  |  | Records the run r of a repetition that matched, before its value is built (runFinish). A repetition that fails drops its run without a call. |
| `flow.hasLit` |  | bool | `lit` | Reports that the input at the position begins with the literal, read in place without recording anything; false where the input cannot be read in place. |
| `flow.matchLit` |  | value, bool | `lit` | Matches the literal at the position and moves past it, recording its expectation on failure. Its results are its value (not used) and whether it matched; on failure the position is unchanged. It counts the position units it advances over, none on failure. |
| `flow.matchClass` |  | bool | `classid` | Matches one character of the class through its membership table and moves past it, recording the class's expectation on failure; reports whether it matched. It counts the position units of the character it advances over, none on failure. |
| `flow.inClass` | ch rune | bool | `classid` | Reports whether the code point ch is in the class. It counts no compute unit: the test examines a character without advancing. |
| `flow.guardFails` | ch rune, more bool | bool | `guard` | Reports that the guard of a class skips its alternative: the character that more (there is one) and ch describe is not in the class, and the nesting limit allows the guard's depth of calls. A guard counts no [compute unit](../runtime/parsing.md#compute-units): it examines the next character without advancing. |
| `flow.guardLitFails` |  | bool | `guard` | Reports that the guard of a literal skips its alternative: the input at the position does not begin with the literal's first character, and the nesting limit allows the guard's depth of calls. It compares the character as the literal does and examines what the literal would ([Slots](../runtime/documents.md#reuse-model)): in code points the character at the position; in bytes the UTF-8 encoding of the character byte by byte, up to the first byte that differs, or the end of the input, except U+FFFD, which also matches one invalid byte and so decodes the character; a folded character matches an ASCII letter in either case. It reads no further input than it examines. In a stream parse the read costs what loading the input costs; in a Document parse it records how far the parse examined the input. A guard counts no [compute unit](../runtime/parsing.md#compute-units): it examines the next character without advancing. |
| `flow.triviaSkips` |  | bool | `triviaguard` | Reports that the guard through trivia of the immediate skips its alternative, and then makes the events of its evaluation ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)). In a parse that keeps every call (a Document's, an observed one) or inserts missing tokens, or where the nesting limit does not allow the guard's depth of calls, it reports false and does nothing. Otherwise it reads the run of the class of the trivia from the position, as the scan reads it, and the character after the run, as each term reads it; where no term can begin there, it makes the events of the evaluation and reports true: one unit for each call on the way, then the walk of the run as the scan of the repetition makes it, which at the scan site of the immediate (if any) is the walk of [Scan Sites](../runtime/parsing.md#scan-sites) with its records, the expectation of the class where the run stops and of each term in order, and the check of the counter. It leaves the position where it was. Every Flow table keeps the guard as this operation; a function lowered without logical units counts no units, and the traced copies of a printed parser keep no guard through trivia. In a suspended stream it demands each character before it reads it, as the walk of the scan does, so it needs no demand before it. |
| `flow.atAnchor` |  | bool | `anchor` | Reports whether the position is at a beginning anchor. It counts no compute unit: it examines the input before the position, without advancing. |
| `flow.atEnd` |  | bool | `anchor` | Reports whether the position is at an end anchor. It reads the character at the position, to tell the end of the input or of a line, and counts no compute unit: it examines input without advancing. |
| `flow.skipTerminal` |  | bool | `terminalprogram` | Runs the terminal region as one program from the position and reports whether it matched; on a match the position moves past it. Its guards may decode the character at the position where `flow.guardLitFails` compares bytes: it runs only in functions that record no examined input, charge nothing and read no stream, and decoding admits the same characters. It counts the position units that each of its terminals advances over, again after the program backtracks. |
| `flow.skipClasses` |  | bool | `classrun` | Matches the classes of the run in turn and reports whether they matched; on a match the position moves past them. On failure the position is past the classes that matched, at the one that did not, whose expectation it records there; the code that fails returns to its mark. It counts the position units of each character it advances over, those before a class that fails included. |
| `flow.callRule` | guard bool (variadic) | value, bool | `rulecall` | Calls the rule from the Operators Rule level. Its results are the rule's value and whether it matched; on a match the position is the end of the rule's match, on failure it is unchanged. The call counts its unit and the key of a memoized rule, as the composition call does. A committed call runs the callee in a committed frame when the caller's frame is committed and the guard, if it is passed one (the result of `flow.minReached`), holds; it anchors the callee's start and releases the anchors that the callee recorded when it returns. Any other call runs the callee in a frame that is not committed. |
| `flow.callOutline` |  | value, bool | `outline` | Runs the node of the outlined call, which a function of its own lowers, under the current frame. Its results are the value of the node, built if Build, and whether it matched. |
| `flow.isolate` |  | expmark |  | Begins an expectation scope at the position and returns its mark. |
| `flow.unisolate` | m expmark | int, expids |  | Ends the expectation scope m. Its results are the farthest failure inside it and its expectations. It charges nothing, as `exp.unisolate` (the [Exec operations](../exec-ir/operations.md)): each expectation was charged when it was recorded, and a merge of them charges each again. |
| `flow.text` | start int | value |  | Returns the input from start to the position. |
| `flow.textOf` | start int, end int | value |  | Returns the input from start to end, the range of a match of the parse. |
| `flow.literalText` | start int | value | `chars` | Returns the text of the literal matched from start, which differs from the literal where it holds the replacement character. Where it differs it takes the input from start to the position, charged as flow.text charges it. |
| `flow.str` |  | value | `chars` | Returns the string constant. |
| `flow.newMatch` | start int, text value | value | `own` | Returns a match value from start to the position with the text. |
| `flow.newNode` | start int, kids vals | value | `branch` | Returns a tuple node, or with List a list node, from start to the position with the children kids. |
| `flow.newTerminalNode` | start int, text value | value | `own` | Returns a terminal of the Node runtime from start to the position, with the text. |
| `flow.textValue` | start int | value | `ruleof` | Returns the value of the rule in the Node runtime that the rule's end makes from a fresh terminal of the input from start to the position: the value of a text capture, whose call evaluated the rule's value-free twin ([Evaluations of Rules](../runtime/parsing.md#evaluations-of-rules)), and of a text rule whose body builds no value, in its end ([Routes](lowering.md#routes)). It charges what `flow.text` charges. |
| `flow.newBranchNode` | start int, kids vals | value | `branch` | Returns a branch of the Node runtime from start to the position: a sequence, or with List a list, of the children kids. |
| `flow.newVals` |  | vals | `room` | Returns an empty list of values with room for the immediate. |
| `flow.kids` | base int | vals |  | Returns the list of the values gathered above base, which it removes from the stack. |
| `flow.shapeSingle` | x value, start int | value, bool | `shape` | Returns the value of x, matched from start by an expression of the shape, where it takes one element, and whether it is a single element (not used). |
| `flow.shapeCapture` | x value, start int | value | `shape` | Returns the value of x, matched from start by an expression of the shape, where it is captured. |
| `flow.scopeValue` | x value, start int | value | `shape` | Returns the value of a scope whose body, of the shape, matched x from start, building a tuple for it if the shape needs one. |
| `flow.attachCaptures` | x value, start int, caps value (variadic) | value | `attach` | Returns x, matched from start, with the captures of the scope attached: the values caps of the scope's slots. The captures become fields of x itself if x is a tuple that was made for the scope and that nothing else holds: at the end of a rule (Own), a tuple with the mark `own`, and in any other scope the tuple that the scope or the captured sequence shaped, which the caller passes. Any other x, one that is itself a capture among them, is first wrapped in a new tuple, with the mark `own` if Own. |
| `flow.attachFrame` | x value, start int, f frame | value | `attach` | Returns x, matched from start, with the captures of the scope attached: the values of the frame f. The captures become fields of x itself if x is a tuple that was made for the scope and that nothing else holds: at the end of a rule (Own), a tuple with the mark `own`, and in any other scope the tuple that the scope or the captured sequence shaped, which the caller passes. Any other x, one that is itself a capture among them, is first wrapped in a new tuple, with the mark `own` if Own. |
| `flow.markState` |  | mark | `statemark` | Returns a mark of the parser state, which flow.reset returns to: the position, and the variable environment, the capture trail, the recovered errors and the insertions on the current path as the immediate names them. |
| `flow.markPos` | m mark | int |  | Returns the position of the mark m. |
| `flow.newFrame` |  | frame | `names` | Returns a new frame for the scope of the names. |
| `flow.frameVal` | f frame | value | `slot` | Returns the value of the slot of the frame f. |
| `flow.keep` | exps expids | expids |  | Returns the expectations exps, kept beyond the scope that recorded them. |
| `flow.makeError` | far int, exps expids | error |  | Returns the syntax error at far with the expectations exps, which a recovery builds: one [compute unit](../runtime/parsing.md#compute-units), a syntax error built. |
| `flow.strict` |  | bool |  | Reports that the parse is a strict pass ([Strict-First Recovery](../runtime/parsing.md#strict-first-recovery)), in which every `#recover` is inert: a `#recover` whose expression fails fails with it, without running its skip, keeping the expectations, recording an error or building an error value. It counts no event and charges nothing. |
| `flow.inserting` |  | bool |  | Reports that the parse inserts missing tokens: a parse with a positive limit of missing tokens of a grammar with [`#missing`](../language/pragmas.md#missing). A guard of a choice skips an alternative only where it does not, since a literal that may insert its text matches where the next character cannot begin it. It counts no event and charges nothing. |
| `flow.insertMissing` | act int, exps expids | error, bool | `insertion` | Inserts the literal of the `#missing` site of the immediate where it did not match, at the position, for the activation of the site's rule that began at act. In a parse that inserts missing tokens, outside a lookahead and the `skip` of an Operators Rule, where the site has not inserted for the activation at the position on the current path, it builds the syntax error of the insertion at the position, with the expectations exps or, inside an `@error` label that flow.missingScope entered in a parse that records expectations, with that label's message alone: one [compute unit](../runtime/parsing.md#compute-units), a syntax error built, which it counts and checks first. It then takes an attempt of the limit of missing tokens, where none remains ending the pass ([Strict-First Recovery](../runtime/parsing.md#strict-first-recovery)), puts the insertion on the current path, records the error as a recovered error, and returns it and true. Otherwise it returns false and inserts nothing. In a parse that inserts missing tokens of a Document, each call, whatever it returns and also where backtracking undoes it, counts as a `#missing` literal that failed to match, which keeps the runs of repetitions around it from being recorded ([Missing Tokens](../runtime/documents.md#missing-tokens)). |
| `flow.newMissingNode` | start int, x error | value | `insertion` | Returns the missing node of the insertion whose error is x, at start, in the Node runtime: an empty terminal of type `missing` with the fields `expected`, the text the literal of the immediate inserts, and `message`, the text of x. |
| `flow.missingValue` | start int, x error | value | `insertion` | Returns the value of the insertion whose error is x, at start, in the typed runtime: an empty missing value with the fields `expected`, the text the literal of the immediate inserts, and `message`, the text of x, the value that converting the missing node of flow.newMissingNode gives. |
| `flow.missingActivation` |  | int |  | Returns the start of the innermost activation of an Operators Rule, the activation that a `#missing` site of a line of the rule inserts for, 0 in a parse that does not insert missing tokens. It counts no event and charges nothing. |
| `flow.missingScope` |  | int | `expid` | Enters an `@error` label around `#missing` sites: in a parse that inserts missing tokens and records expectations, where no label is entered, the message of the immediate becomes the expectation of the insertions inside. Returns the label entered before, which flow.missingScopeEnd restores. |
| `flow.missingScopeEnd` | prev int |  |  | Leaves the `@error` label that flow.missingScope entered, restoring the label prev that it returned. |
| `flow.missingLen` |  | int |  | Returns the mark of the current path of insertions for flow.resetMissing, 0 for an empty path and in a parse that does not insert missing tokens. It grows with each insertion, and where a result that holds one is taken and none is recorded anew. |
| `flow.resetMissing` | n int |  |  | Drops the insertions on the current path after the mark n, so that their sites may insert at their positions again; the attempts they took stay taken. It counts no event: the insertions it drops were counted where they were made or restored. |
| `flow.inputDemand` |  |  | `demand` | Demands the input of a read past the position, as the literal's bytes or one complete character at the position: a suspended stream waits for it, a complete input does nothing. It charges nothing. Only lowerings with `Suspend` emit it. |
| `flow.errorValue` | start int, x error | value | `own` | Returns the value of the recovered error x over the input from start to the position. |
| `flow.newErrorNode` | start int, x error | value | `own` | Returns the error node of the recovered error x in the Node runtime, over the input from start to the position. |
| `flow.freshNode` | x value | value |  | Returns x if it is a node with the mark `own`, or nil. |
| `flow.convertResult` | x value, owned value (variadic) | value | `conversion` | Returns the value x of the rule converted to the rule's node type; with Owned, the only owned argument is the fresh node of the body, which converts in place. |
| `flow.useCtx` | start int | ctx |  | Returns a new context for the action of the rule entered at start. |
| `flow.pred` | caps value (variadic) | bool | `predicate` | Evaluates the predicate with the captures caps (or the current frame) and reports whether it holds. |
| `flow.bind` | caps value (variadic) | bool | `binding` | Binds the variable of the binding to the value of its expression, evaluated with the captures caps (or the current frame), and reports whether the evaluation succeeded. |
| `flow.eval` | c ctx, caps value (variadic) | value | `action` | Returns the value of the action of the function's rule, evaluated in the context c with the captures caps (or the current frame). |
| `flow.ctxFinish` | c ctx, x value | value |  | Returns the value x of an action finished in the context c: a struct that c made takes the range of the rule, and the values that c made are forgotten. It searches the values that c made for x; building values charges nothing, and its cost is bounded by the number of the values that c made. |
| `flow.finishMade` | x value, start int | value |  | Returns the struct x, which the action of the rule entered at start made as its result, as the value of the rule: it takes the range from start to the position. The action does not record x among the values that it makes, so nothing searches them. |
| `flow.finishRead` | x value, start int | value |  | Returns the result x of an action, which is no struct that the action recorded as made, as the value of the rule entered at start: a node stays as it is, nil stays nil, and a value that is not a node is boxed with the range from start to the position. |
| `flow.finishScope` | x value | value | `ruleof` | Returns the scope value x as the value of the rule in the Node runtime: a node with the mark `own` takes the kind that names the rule in a parse with source information and loses the mark, and the value converts to the node type of the rule, if it has one, in place where x had the mark. |
| `flow.box` | x value, start int | value |  | Returns the scalar x, the result of the action of the rule entered at start, boxed with the range from start to the position. |

## Immediate Operands

The immediate of a call has a Go type that the declaration of the operation names and that verification checks (see
[Immediate Operands](../code-ir/module.md#immediate-operands)). The Immediate column names the type by its lower-cased
name without the package. The immediates are the following; a listing prints each in brackets before the arguments (see
[Text Form](text-form.md)).

- `silence`: the change of the silent depth, and for a lookahead its site and, at its end, whether its body matched.
- `site`: the number of a skip-run, run or scan site.
- `resume`: a repetition that a Document parse resumes, its least and greatest number of elements (-1 for no bound), and
  whether the values of its elements hold no position, so that reused elements may move with an edit.
- `runwalk`: a run site, whether its iterations have values, and whether its records are keyed by the values of the
  variables of the site's key rather than by the position alone.
- `slot`: a capture slot of a frame.
- `expectation`: an expectation of the grammar, and whether it is the message of a failed `@error`.
- `expid`: an expectation of the grammar, by its index in the expectations of the module's
  [tables](functions.md#tables). The other immediates name an expectation the same way.
- `spread`: whether the children of a tuple node are appended instead of the node.
- `rulecall`: the rule that a call names, the level of the Operators Rule it is called from, and whether the call is
  committed.
- `keep`: the offsets from the start of a choice that its later alternatives read before they fail, in bytes and in
  UTF-16 units; 0 for an anchor that is no choice's.
- `outline`: an outlined call, by its number, the slots of the capture scope of the current frame, and whether the call
  builds the node's value. The lowering of a module numbers the distinct outlined calls (a node, run under a frame with
  these slots, building or not) from 0 in the order it makes them; the plan of the module's table finds the function
  that runs the node of each by its number.
- `observedskip`: the rule call that the alternative a guard skips begins with, as the grammar writes it: the name of
  the rule and the level of the skipped call, its minimum binding level as `rulecall` and a trace event count it (0
  for a call that names no level).
- `chars`: a string: the text of a literal, a string or the name of a rule.
- `own`: whether the node that the operation makes can become the value of its rule or operand line
  ([Own Values](../core-ir/attributes.md#own-values)). The node is then marked, and the end of the rule or the line, which
  writes the rule's name or type to a marked node only, clears the mark. A Go parser marks nodes so; a TypeScript parser
  needs no mark, and its printer does not read the immediate.
- `branch`: whether a node is a list, rather than a tuple, and `own` for it.
- `insertion`: a `#missing` site and the literal that it inserts, and `own` for its node.
- `room`: the room of a new list of values.
- `attach`: the slot names of a scope, whether the captures are the values of a frame instead of variables, and `own` for
  the value of a rule.
- `statemark`: which parts of the state besides the position the code between a mark and its reset may change: the
  environment, the trail of capture writes and the recovered errors.
- `conversion`: the rule of a result conversion, and whether the fresh node of the body is passed in place.
- `names`: the slot names of a capture scope, which printers declare once.
- `predicate`, `binding` and `action`: the number of the action site of the predicate, the binding or the action of the
  rule in the Action module of the table ([Action Expressions](../exec-ir/lowering.md#action-expressions)), the
  variable that a binding binds, and the captures that the function of the site reads, which are the slot names of the
  scope or the current frame.
- `lit`: a literal: its text, whether it is case-insensitive, and its expectation, which the empty literal has none of.
- `classid`: a character class, by its index in the classes of the module's [tables](functions.md#tables).
- `guard`: the terminal that a guard tests first: the first code point of a literal and whether it is
  case-insensitive, or a class; its expectation; and the depth of calls that the guard adds.
- `anchor`: the kind of an anchor: the beginning or the end of the input or of a line.
- `classrun`: a run of single characters of classes, as the classes in turn.
- `shape`: the static shape of a value, and `own` for the tuple that is made for it.
- `terminalprogram`: the program of the value-free terminal expression of a terminal region that the operation
  matches, made of case-sensitive literals and classes in sequences, choices, options and negative lookaheads. The pass
  that writes the operation assembles the expression into the operations of the runtime's terminal program, with a
  guard on each alternative of a choice that begins with a literal or a class. The program holds its classes as ranges
  and its literals as text, and its expectations as `expid` names them, in the order in which it first records them;
  the empty literal's is its quoted text, `""`. A printer only numbers those expectations in its parser and names the
  classes and literals.

## Quantities

The cost bound of a Flow operation (see [Costs](../code-ir/module.md#costs)) is in terms of the quantities below. An
operation of constant work charges nothing, because the call or the step around it has paid. The values that the parse
builds, gathers, takes off, drops and attaches captures to charge nothing ([Cost](../runtime/parsing.md#cost)); the value
of a recovered error charges a unit and its message. An operation whose Go form is a
[composition](../exec-ir/compositions.md) is bounded by what that composition charges.
An operation with a cost is declared No return ([Operations](../code-ir/module.md#operations)), since a check ends
the parse when a limit is exceeded; the verifier rejects one that is not.

| Quantity | Measures |
|:--|:--|
| `lit` | The code points of the operation's literal. |
| `classes` | The classes of the operation's class run. |
| `terminal` | The steps of the operation's terminal program. |
| `ranges` | The ranges of the operation's class that a membership test compares: of the class of the immediate, or of the class that a guard tests first (none for a literal). |
| `body` | The units that the body of a called rule, or the code of a predicate, binding or action, charges. |
| `text` | The code points of the input that a value copies: in a [stream](../runtime/streaming.md) parse, the length of a text. |
| `merge` | The units of the compositions over the expectation record (`expect`, `keep` and `mergeExpected`) for the expectations that the call records, keeps or merges, as the quantity `merge` of the [Exec dialect](../exec-ir/machine.md#quantities) measures them. |
| `call` | The units of the call protocol around a rule body (the composition `call`): the first-call record, the memo's lookups and stores and the growth of their tables. |
| `vals` | The values of the list that the call returns, which bound the elements of a record that it copies. |
| `stream` | The work of a stream parse at the call: loading, compacting and scanning its buffer, and the commit of a delivered element (the composition streamCommit); 0 outside a stream parse. |
| `error` | Building a syntax error: a unit for each expectation, the steps of sorting their descriptions and of finding the line, and at the first error of a parse of a whole input, a unit for each code point that the table of line starts reads. |
| `error_text` | The size of the message of a recovered error that a value holds: its bytes and a unit for each of its parts. |
| `key` | The run key of a walk of a run site that is not free of the environment: reading and hashing the values of its variables, comparing them with the key of a record and binding the variables of a record taken, each charged as for a memo key; 0 for other sites. |
| `records` | The records that the end of a walk of a skip-run or run site stores: one for each position that the walk visited while recording. |
| `walk_vals` | The values that a walk of a run site whose iterations have values holds at its end: those it gathered and those of the record it took. |
| `made` | The values that the context of an action made ([Values Made](../exec-ir/values.md#values-made)) which finishing the action's value searches for it: those up to it, all of them when it is a struct that the context did not make, and none when it is no struct. |
| `deps` | The dependencies that a lookahead which ends in a context of left recursion stores with its outcome, as `deps` of the Exec stage measures them; none outside such a context and for a lookahead that read no seed. |
| `table` | The work of storing the outcome of a lookahead in the context table at its position, as `table` of the Exec stage measures it: one for the store, one for each dependency set of the head that it scans and one for each result under the values the set selects that it compares; none where `deps` is none. |

A conformance test of the generated Go parsers checks every call of a Flow operation against its bound and its
contract, with the input read through the reference model of the input.
