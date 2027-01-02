# Compositions

A composition is a function of Code IR at the Exec stage that every runtime shares: an algorithm that each runtime would otherwise
write for itself, written once over the operations of the abstract machine. A composition declares the features it can be
specialized for, and a runtime prints the specializations it needs (see [Specializations](#specializations)). The
compositions are listed below by the mechanism they write, each with its declaration as the
[text form](printing.md#catalog-entries) writes it and its meaning.

## Calls

The call protocol of a rule: deferred memoization, the memo with its reuse conditions, the dependency memo of left-recursion contexts, store and restore on failure, nesting, statistics, observation and the bookkeeping of a Document.

Specialized for `units`, a call counts the [compute units](../runtime/parsing.md#compute-units) of the protocol: one
for the call, whether the memo answers it or not, with a check of the counter if the rule is on a cycle of the call
graph (`rule.cyclic`); the key of a rule that a parse from scratch memoizes (`units.key`); one for each step of a
growth, with a check; and one for each entry of recovered errors taken where a result is stored (`rec.entries`
before `rec.since`), with a check. It makes none of the charges of `budget`: keeping and merging expectations and the
Document's own work count nothing. The loops of an Operators Rule check the counter at each back-edge, and
`streamEmit` checks it before it delivers an element and before it commits.

A call of a threshold rule, in a parse that keeps threshold entries (`rule.threshold`), follows the
[threshold policy](../runtime/parsing.md#evaluations-of-rules) instead: it looks its key up only where the start
table marks the position (`thr.marked`), isolates its expectations at every call, and stores its result only if the
evaluation was long (`thr.long`), marking its start (`thr.mark`). It counts the key of the rule where it looks it up
and where it stores, and nowhere else.

A call tests `rule.threshold` only where its rule can be a threshold rule: `thresholdCall` and `engineThresholdCall`
are the calls of the threshold rules, and of the callers that do not know their rule, such as the entry of a parse.
`call` and `engineCall`, the calls of every other rule, test nothing of the policy.

A call of a value-less lexical twin (`rule.lexical`) in a Document parse looks its key up as the call of every rule
that a Document memoizes does, and stores its result only if the evaluation
[goes far](../runtime/documents.md#reuse-model): it matched and its end is 16 position units or more past its start
(`thr.far`), or the twin is a threshold rule (`rule.reaches`) and the evaluation was long (`thr.long`), whether or not
it matched. An evaluation that it does not store keeps nothing: no copy of its expectations and no recovered error.
`memoized` and `callEnd` are the only compositions that test it.

| Declaration | Meaning |
|:--|:--|
| `func firstCall(r Rule) bool` | Records a call of the memoized rule r at the position and reports whether its memoization is deferred, so that the call is not memoized: in a parse that defers memoization (seen.defers), for a rule with a seen index (rule.seen), as seen.first decides. A result is reused only when a rule is called again at a position, which is rare, so deferring memoization to the second call saves a memo entry for each position where the rule is called once, and evaluates the body of a rule at most twice per position, binding level and combination of variable values. |
| `func call(r Rule, min int) (Value, bool) [document, observe, missing, typed, budget, units]` | Calls rule r at binding level min: unmemoized while its memoization is deferred, and otherwise through the memo and the dependency memo of left-recursion contexts, growing the seed of a left-recursion leader. A node call that is also the entry of Document parses first hands a Document parse and an observed parse to its tracked path (tracked). |
| `func thresholdCall(r Rule, min int) (Value, bool) [document, observe, typed, budget, units]` | Calls rule r at binding level min where r is a threshold rule or the caller does not know that it is none: under the threshold policy if the parse keeps threshold entries of r (rule.threshold), and as call does otherwise. |
| `func callMemo(r Rule, inv Body) (Value, bool) [document, observe, missing, typed, units]` | The memoized part of a rule call, for the rule r at binding level 0 invoked by inv: the rule is called at the position again, or its memoization is no longer deferred. |
| `func memoBegin(r Rule, st CallState) (Value, bool, bool) [document, observe, missing, typed, units]` | Begins the memoized part of a call of rule r at binding level 0, which is not a leader, in a parse that reads no Document: it returns hit set with a result that the call reuses, and otherwise saves in st what memoEnd needs. Together with memoEnd it is callMemo split around the body, which a generated call of a lowered rule runs between them. |
| `func memoEnd(r Rule, st CallState, v Value, ok bool) (Value, bool) [document, observe, missing, typed, units]` | Ends the memoized part of the call of rule r whose state memoBegin saved in st, with the value v and success ok of its body: it records the result where its dependencies send it, and restores the state from before the call, as callMemo does after it runs the body. |
| `func fastLookup(r Rule) int [units]` | Looks up a call of the memoized rule r at binding level 0 in the fast tier of a generated parser, whose generated code evaluates the body itself. The generated code has made the events of the call before it, as call makes them for the flags of r, which it knows: the unit and its check, and firstCall, which has not deferred the memoization. fastLookup returns whether the memo answers the call, matched with the position at the end of the match or failed, or the call evaluates the body and stores the result with fastStore. The generated code also grows a left-recursion leader itself, between fastLookup and fastStore, and answers the leader's left calls from the growth, so they do not make this call. The fast tier's subset has no growth in the context of another, Documents, observation, missing tokens, expectations, recovered errors or rules that read variables, so the bookkeeping that only these need, the units of the key included, is empty in it. |
| `func fastStore(r Rule, start int, ok bool) [units]` | Stores the outcome ok of the evaluation of the body of rule r from start, for which fastLookup asked a store, as call stores it. The position is the end of a match. For a failure it may be any position from start on, which the entry does not keep (`memo.end`). |
| `func fastLookupValue(r Rule) (Value, int) [units]` | fastLookup for a table that builds values: a call that the memo answers with a match also returns the value that the memo holds for it. |
| `func fastStoreValue(r Rule, start int, v Value, ok bool) [units]` | fastStore for a call that made the value v, which it stores with the outcome. |
| `func fastThreshold(r Rule, start int, ok bool) [units]` | fastStore for a long evaluation of the threshold rule r, whose result it stores as a threshold entry, as threshold does, and marks its start in the start table. The generated code asks fastLookup for such an entry only at a start that the start table marks. |
| `func fastThresholdValue(r Rule, start int, v Value, ok bool) [units]` | fastThreshold for a call that made the value v, which it stores with the outcome. |
| `func grow(r Rule, min int) (Value, bool) [typed, missing, units]` | Grows the seed of a left-recursive leader from a failure: it evaluates the body again while the match gets longer, and returns the last longer result. A growth in a context takes its steps through the context, which may give them without evaluating the body. Outside a context, the form specialized for missing also drops the tokens that each adopted step inserted. |
| `func observed(r Rule, min int) (Value, bool) [document, observe, typed]` | A rule call in an observed parse: it reports the call to the observation, with how far it examined the input, which an observed parse tracks (doc.tracking), around the call without observation: the typed call, which observes nothing itself, or the node call of the tracked path without observation. |
| `func observedPlain(r Rule, min int) (Value, bool) [document, observe]` | The plain invocation of a rule in an observed parse: it reports the invocation to the observation as observed reports a call. |
| `func invokePlain(r Rule, min int) (Value, bool) [missing, units]` | Runs the body of rule r, which has no captures, at binding level min, and returns the rule's value: what rule.invokePlain does. Specialized for units, it counts the unit of the call, checked for a rule on a cycle of calls, before the rule takes a nesting level; it runs the body in the caller's frame with the cut flag cleared, and restores the flag, the trail and the variable environment; a failure restores the position and drops the errors the body recovered, and, specialized for missing, the tokens it inserted. A target may print it for one rule, with the body of that rule in place of rule.body. |
| `func invoke(r Rule, min int) (Value, bool)` | Runs the body of rule r at binding level min in a frame of its own and returns the rule's value: what rule.invoke does after the unit of the call, outside Document parses and the missing-token mode. The rule takes a nesting level while the body runs with the cut flag cleared, and the caller's frame, cut flag, trail and variable environment are restored after it, and the frames that the call opened are given back; on failure the position is unspecified, as for rule.invoke. |
| `func unmemoized(r Rule, min int) (Value, bool) [missing]` | Calls rule r at binding level min without memo bookkeeping, as call does while the rule's memoization is deferred: its expectations need no isolation, and a failure restores the position and the recovered errors. |
| `func memoized(r Rule, min int) (Value, bool) [document, observe, missing, budget, units]` | Calls rule r at binding level min through the memo, as call does once the rule's memoization is no longer deferred, with the observation of a reuse and, in a Document parse, the bookkeeping of how far each call examined the input. |
| `func document(r Rule, min int) (Value, bool) [document, budget, units]` | A rule call in a Document parse, which memoizes the rules that the Document reuses and records the input each call examined. The enclosing call's examined input is restored however the call ends, an interruption included, so that a parse after it starts from the state it would start from otherwise. |
| `func threshold(r Rule, min int) (Value, bool) [document, observe, typed, budget, units]` | Calls the threshold rule r at binding level min in a parse that keeps threshold entries (rule.threshold): it reuses the entry stored for the call if the start table marks the position, and otherwise evaluates the body with the expectations of the call isolated and stores the result only if the evaluation was long. The caller has counted the unit of the call. |
| `func thresholdHit(r Rule) (Value, bool, bool) [document, observe, typed, budget, units]` | The first part of threshold at binding level 0 for a generated call that evaluates the body of the rule r itself, at a position that the start table marks: it returns hit set with the result of the entry that the call reuses, and hit clear if the call evaluates. |
| `func thresholdStore(r Rule, start int, rec int, m ExpMark, v Value, ok bool) [document, observe, typed, budget, units]` | The last part of threshold at binding level 0 for a generated call that evaluated the body of the rule r itself from start, with the value v and success ok: rec is the mark of the recovered errors and m the isolation of the expectations from before the evaluation. A failure leaves the position and the recovered errors as they were at start; it stores the result if the evaluation was long and ends the isolation. |
| `func thresholdLeave(start int, rec int, m ExpMark, ok bool) [document, observe, typed, budget, units]` | thresholdStore for an evaluation that was not long (thr.long), which stores nothing: a generated call tests thr.long itself and so passes a value only to a store. |
| `func callBegin(r Rule, min int, st CallState) (Value, bool, bool) [document, observe, missing, budget, units]` | Begins a memoized call of rule r at binding level min, with the engine's bookkeeping of the input each call examines: it returns hit set with a result that the call reuses, and otherwise saves in st what the end of the call needs. |
| `func callEnd(r Rule, st CallState, v Value, ok bool) (Value, bool) [document, observe, missing, budget, units]` | Ends the memoized call of rule r whose state its begin saved in st with the value v and success ok of its body, or of the growth of a leader: it records the result where its dependencies send it, and restores the state from before the call. |
| `func thresholdBegin(r Rule, min int, st CallState) (Value, bool, bool) [document, observe, missing, budget, units]` | Begins a call of the threshold rule r at binding level min in a parse that keeps threshold entries (rule.threshold), as callBegin begins a memoized call: it returns hit set with the entry that the call reuses, which it looks up only where the start table marks the position, and otherwise saves in st what the end of the call needs. |
| `func thresholdEnd(r Rule, st CallState, v Value, ok bool) (Value, bool) [document, observe, missing, budget, units]` | Ends the call of the threshold rule r whose state its begin saved in st with the value v and success ok of its body: it stores the result only if the evaluation was long, marks its start in the start table, and restores the state from before the call. |
| `func engineCall(r Rule, min int) (Value, bool) [document, observe, missing, budget, units]` | Calls rule r at binding level min in the engine: unmemoized while its memoization is deferred, and otherwise between the begin and the end of the split call protocol, growing the seed of a left-recursion leader. A parse that reads a Document makes the call of `engineCallDoc` instead, which is decided by one test of a field that the parse sets once. |
| `func engineThresholdCall(r Rule, min int) (Value, bool) [document, observe, missing, budget, units]` | Calls rule r at binding level min in the engine where r is a threshold rule or the caller does not know that it is none: between thresholdBegin and thresholdEnd if the parse keeps threshold entries of r (rule.threshold), and as engineCall does otherwise. |
| `func engineCallDoc(r Rule, min int) (Value, bool) [document, observe, missing, budget, units]` | `engineCall` for a parse that reads a Document. Under the default limit, what a parse from scratch does not do is Document work and leaves the count against the limit: the memo protocol (its deferral, the begin and the end of the call) of a rule that a parse from scratch does not memoize. |
| `func body(r Rule, min int) (Value, bool) [document, missing, budget, units]` | A rule call on the tracked path without observation: the Document call in a Document parse, and otherwise the unmemoized call while the rule's memoization is deferred and the memoized call after. |
| `func tracked(r Rule, min int) (Value, bool) [document, observe]` | A rule call in an observed or Document parse: the observed call in an observed parse, and otherwise the call without observation. |

## Expectations

Recording an expectation, keeping a set and merging a set at a position.

| Declaration | Meaning |
|:--|:--|
| `func expect(pos int, id ExpID) [budget]` | Records that id was expected at pos: an expectation before the farthest failure or in a lookahead is dropped, one past it starts the record anew, and one at it joins the entries. It records no examined input: the read that failed at pos recorded what it examined. In a parse that does not record expectations, a record that holds the placeholder only moves its position (`exp.advances`, then `exp.advance`), which is the common case: a parse fails at a new farthest position at nearly every token. The generated Go runtime prints one form for every parse, and splits the recording from the early return for a silent position or one before the farthest failure, so that the early return inlines into the generated code. |
| `func mergeKept(far int, k ExpKept) [budget]` | Records the expectations that a memo entry kept at far, as expect does for each of them. |
| `func mergeExpected(far int, s ExpSet) [budget]` | Records the expectations of s at far, as expect does for each of them, so that the expectations of a call that a memo entry or a finished isolation kept become those of the enclosing record. s may alias the stack above the current record: writes only happen below the read position. |
| `func keep(s ExpSet) ExpKept [budget]` | Returns the expectations of s as a set that outlives the record, for a memo entry, a context or a recovery to keep: the empty set for none, the set kept last when it has the same entries in the same order, and otherwise a copy, which becomes the set kept last. |

## Streams

The delivery of the elements of a `#stream` repetition and the commitment of the input before them.

| Declaration | Meaning |
|:--|:--|
| `func streamCommit(pos int) [stream]` | Makes it final that the parse never backtracks before pos: the input before pos - 1 is discarded (the preceding unit stays for detecting line starts), the memory the committed elements held is released, and the memo and the records before pos are pruned once at least a window of input was committed since the last pruning. |
| `func streamEmit(v Value, end int) [stream, units]` | Passes a committed element v of the start rule's #stream repetition to the caller and commits the input before end. The recovered errors committed so far are reported first, so that an error of the diagnostic callback ends the parse before the element is delivered. Elements are final once emitted: a caller error ends the parse unchanged. |
| `func streamsIn(id int, rec bool) bool [stream]` | Reports whether the #stream repetition of the rule id streams: the parse delivers elements, the rule is its start rule, and the rule runs at the top (a recursive rule counts its entries, so its outermost entry is the first; any other rule is entered once). |

## Operators Rules

The loop of an Operators Rule: the longest operator match, binding levels, prefix commitment and the order of application. The functions that end in `Begin`, `Next`, `Step`, `Prefix`, `Rhs`, `Operand`, `Start`, `Loop` and `Led` are the same loop split at each place where it runs grammar code, for a target that runs grammar code between them instead of inside an operation.

| Declaration | Meaning |
|:--|:--|
| `func reset(m Mark) [missing]` | Returns to the backtracking point m: the position, the variable environment, the recovered errors and the captures (undoing the trail) become what they were when m was taken. |
| `func skipTrivia(r Rule) [missing]` | Skips the trivia of the Operators Rule r, if it has any, in a lookahead: a failed skip leaves the parse as it was, and one that matches discards the errors recovered in it, as a lookahead does. |
| `func longest(l Operators, t Dispatch) Attempt [budget, missing, units]` | Tries every operator of l from the position and returns the longest match, the first declared among equals, or the null attempt; with a dispatch table t of l, it reads the row of the character at the position (`opr.row`) at the first operator that a row of t can leave out (`opr.firsts`), after the operators before it ran and after the check of the units that precedes it, where that operator demands the character, and passes over each operator that the row leaves out, after the check of the units that precedes every operator, recording the expectations of the operator's first terminals in order (`opr.first`, through `expect`), as the line would record them when it failed there; it records whether a candidate failed after a cut in the component `operators`. The parse is left at the position, with the captures of each candidate in its frame. |
| `func operatorsParse(r Rule, min int) (Value, bool) [budget, missing, units]` | Parses an expression of the Operators Rule r with operators that bind tighter than min, as the body of r: an activation of its own, which begins with an empty carry and gives the carry of its caller back when it returns, so that no carry passes into or out of it. In the missing-token mode the activation also begins at the position for the #missing sites of the lines, and gives the activation of its caller back when it returns. |
| `func operatorsLevel(r Rule, min int) (Value, bool) [budget, missing, units]` | Parses an expression of the Operators Rule r with operators that bind tighter than min, as a level of the activation that calls it. Each level of its recursion (the operand of a prefix operator, the right operand of an infix operator) counts against the nesting limit, like the entry of a recursive rule. |
| `func operatorsExpr(r Rule, min int) (Value, bool) [budget, missing, units]` | Parses an operand, or a prefix application, and then applies the operators that follow it while they bind tighter than min: the longest operator match wins, a non-associative operator does not apply again at its own level, a right-associative one parses its right operand at one level less, and a failed right operand ends the loop before the operator unless the operator cut. An operator that binds tighter than the last one applied, or than the prefix operator of the start, ends the loop: its right operand refused it, so it cannot apply to the operator as a whole. |
| `func operatorsNud(r Rule) (Value, bool) [budget, missing, units]` | Parses the start of an expression of the Operators Rule r: the application of the longest prefix operator to its operand, or else the first operand line that matches. A failure after a cut fails the expression. |
| `func operatorsParseTyped(r Rule, min int) (Value, bool) [budget, missing, typed, units]` | Parses an expression of the Operators Rule r with operators that bind tighter than min, as the body of r: an activation of its own, which begins with an empty carry and gives the carry of its caller back when it returns, so that no carry passes into or out of it. In the missing-token mode the activation also begins at the position for the #missing sites of the lines, and gives the activation of its caller back when it returns. |
| `func operatorsLevelTyped(r Rule, min int) (Value, bool) [budget, missing, typed, units]` | Parses an expression of the Operators Rule r with operators that bind tighter than min, as a level of the activation that calls it. Each level of its recursion (the operand of a prefix operator, the right operand of an infix operator) counts against the nesting limit, like the entry of a recursive rule. |
| `func operatorsExprTyped(r Rule, min int) (Value, bool) [budget, missing, typed, units]` | Parses an operand, or a prefix application, and then applies the operators that follow it while they bind tighter than min: the longest operator match wins, a non-associative operator does not apply again at its own level, a right-associative one parses its right operand at one level less, and a failed right operand ends the loop before the operator unless the operator cut. An operator that binds tighter than the last one applied, or than the prefix operator of the start, ends the loop: its right operand refused it, so it cannot apply to the operator as a whole. |
| `func operatorsNudTyped(r Rule) (Value, int, bool) [budget, missing, typed, units]` | Parses the start of an expression of the Operators Rule r: the application of the longest prefix operator to its operand, or else the first operand line that matches. A failure after a cut fails the expression. Besides its value it returns where the value starts: a value that is not a node has no span of its own. |
| `func triviaBegin() Mark [budget, missing, units]` | Begins the trivia of an Operators Rule: the caller runs the trivia expression and passes the mark to triviaEnd. |
| `func triviaEnd(m Mark, ok bool) [budget, missing, units]` | Ends the trivia that triviaBegin began, whose expression reported ok, as skipTrivia does. |
| `func longestBegin(st LongestState, l Operators, t Dispatch) [budget, missing, units]` | Begins the longest match of the operators l at the position, in the empty record st, with their dispatch table t or the null table: the steps of the match read the row where longest reads it, each step at its first operator that a row can leave out, and pass over the operators that the row leaves out, as longest does. |
| `func longestNext(st LongestState) (Line, bool) [budget, missing, units]` | Returns the first line of the match st, which the caller runs and passes to longestStep, and false if it has none. |
| `func longestStep(st LongestState, v Value, ok bool) (Line, bool) [budget, missing, units]` | Ends the line of the match st that the caller ran, with its value v and success ok, as longest does for each operator, and returns the next line. It returns false after the last one, when the record holds the match and the parser whether a candidate failed after a cut. It is one step, not two, because the bytecode VM pays for a call at every line of every match. |
| `func nudBegin(st NudState) [budget, missing, units]` | Begins the start of an expression in the empty record st, after its trivia. |
| `func nudPrefix(r Rule, st NudState) (int, bool) [budget, missing, units]` | Settles the longest match of the prefix operators in st: it applies the operator and returns the binding level of its operand, or 0 for no operator, with false when the start fails. |
| `func nudRhs(r Rule, st NudState, rhs Value, rok bool) (Value, bool, bool) [budget, missing, units]` | Ends the application of a prefix operator to its operand rhs, whose parse reported rok: with done set it returns the result of the start, and otherwise the parse goes on with the operand lines. |
| `func nudNext(r Rule, st NudState) (Line, bool) [budget, missing, units]` | Returns the next operand line of the start st, which the caller runs and passes to nudOperand, and false after the last one, when the start fails. |
| `func nudOperand(r Rule, st NudState, v Value, ok bool) (Value, bool, bool) [budget, missing, units]` | Ends the operand line that nudNext returned, with its value v and success ok: with done set it returns the result of the start, and otherwise the next line is tried. |
| `func exprBegin(st ExprState) [budget, missing, units]` | Begins the expression st, before its start. |
| `func exprStart(r Rule, st ExprState, lhs Value, ok bool) (bool, bool) [budget, missing, units]` | Takes the start lhs of an expression, whose parse reported ok, into the record st: done is set when nothing can follow it. |
| `func exprLoop(st ExprState) bool [budget, missing, units]` | Begins an iteration of the loop of the expression st. When the iteration takes the carry, it puts the carried match in the record and returns true; otherwise the caller skips the trivia, runs the longest match of the operators into the record, and passes false to exprLed. |
| `func exprLed(r Rule, st ExprState, took bool) (bool, bool, int) [budget, missing, units]` | Settles the match in the record st, which the iteration took from the carry if took is set, and otherwise keeps as the carry: with done set it ends the expression, with the level of a right operand to parse it returns that level, and with a negative level the loop goes on. |
| `func exprRhs(r Rule, st ExprState, rhs Value, rok bool) (bool, bool) [budget, missing, units]` | Ends the application of an infix operator to its right operand rhs, whose parse reported rok: with done set it ends the expression, and otherwise the loop goes on. |
| `func activationBegin() (Carry, int) [budget, missing, units]` | Begins an activation of an Operators Rule, before the expression of its body: it returns the carry of the caller and the start of the caller's activation, which the caller passes to activationEnd when the expression ends, and empties the carry and begins the activation at the position, as operatorsParse does. |
| `func activationEnd(outer Carry, act int) [budget, missing, units]` | Ends the activation that activationBegin began, giving back the carry outer and the activation act of the caller. |

## Documents

The application of the edits of a Document to a memo entry when a lookup finds it.

| Declaration | Meaning |
|:--|:--|
| `func memoAdvance(e Entry, pos int, log EditLog) bool [document, budget]` | Applies to the memo entry e, found at the position pos of the current text, the edits of log it does not account for yet, and reports whether it is still valid. An entry that examined only input before an edit stays, one that examined only input after it moves by the edit's change in length, unless it is pinned or holds recovered errors, and any other is invalid. The walk goes from the last edit back, since the position that it knows is the one after all of them. An entry that lags behind more than 128 edits is invalid. A form specialized for budget charges one unit for each edit it applies, as work of the Document that a parse from scratch does not do. The entry changes only if it is still valid, and after every charge: one that is not valid stays in its slot until a store replaces it, and a lookup before that applies the same edits again. |

## Repetition Runs

The repetition runs of a Document ([Runs](../runtime/documents.md#reuse-model)): which record a
repetition takes over, which recorded elements it reuses, and what it records. A backend runs the
repetition and its element itself and calls these around the element. They count no event; the forms
specialized for a budget do the bookkeeping of the expectations in a free region.

The old elements of a run are kept in a tree whose parts summarize their elements, and a run replays
the old elements by spans (runReplay), so the operations that read the old run take a range. What a
replay needs of n old elements, the greatest end of the input they examined, the least start of it and
the expectations at the farthest position, is read from the summaries in steps that depend on the depth
of the tree and not on n, and the searches for the element to resync at (run.oldSeek, run.oldPast,
run.oldBar) are made on the summaries too. A run takes each span whole: the values stay in the list of
the old run, and the list of the new run, which its record keeps, shares the span under one shift of the
edit (runTake).

| Declaration | Meaning |
|:--|:--|
| `func runStart(r Run, site int, min int, max int, shiftable bool, seeded bool) [document, budget]` | Starts the run r of the repetition site, with at least min and at most max elements (max -1 for no bound), at the position, and finds the record it takes over: the record of this site here that this parse made, or that the parse before made of the same text; or else, when exactly one edit [a, b) by delta came since the parse before, the record of that parse here when the position is at most a, or at the position less delta when it is at least b + delta. Between them no record is taken. shiftable tells whether the values of the elements hold no position, so that the run may reuse old elements that the edit moved; seeded tells whether an element may read the current result of a growth that is open where the element starts, which runFinish asks. |
| `func runMore(r Run) bool [document, budget]` | Reports whether the run r may take another element: no reused element ended it, and it has fewer than its maximum. |
| `func runReplay(r Run, i int, n int, shift int, valueShift int, gen int) [document, budget]` | Replays the n old elements of the run r from i, moved by shift offsets and their values by valueShift positions since the parse that recorded them when the Document had had gen edits: it replays what evaluating them did (the examined input, the expectations, the position and the statistics) as one step, and takes them for the run (run.takeSpan). |
| `func runPrefix(r Run) int [document, budget]` | Replays the old elements of the run r from k on that examined only input before the edit since the old run, whatever the edit's change in length, up to what the run may take, and returns how many; it returns 0 when the reused prefix ends: at an element that examined input at or after the start of the edit, at the end of the old run, after an element that ended the run, or at once when the old run is the one that the edit moved here. |
| `func runResync(r Run) bool [document, budget]` | Reports whether the run r is back in step with its old run after the edit: an old element starts where the next element would, moved by the edit, and it and every old element after it examined only input after the edit; their values move with the edit only if the run is shiftable. runTail then reuses them. |
| `func runTail(r Run) int [document, budget]` | Replays the old elements after the edit that runResync found the run r in step with, from the next on, moved by the edit, up to the end of the old run or what the run may take, and returns how many; it returns 0 at the end of the old run or when the run may take no more elements. |
| `func runTake(r Run) int [document, budget]` | Takes the next span of old elements that the old run supplies to the run r, when runMore(r) holds, and returns how many it took: first the reused prefix (runPrefix), then, once the run is back in step with the old run after the edit (runResync), the old elements after it (runTail). It returns 0 when the repetition evaluates its next element instead. The values of the elements it takes stay in the old run, from which the list of the run takes them whole (run.takeSpan). |
| `func runBegin(r Run) [document, budget]` | Starts evaluating an element of the run r: its examined input and its expectations are recorded apart from those of the enclosing call, so that the run can record them with the element. |
| `func runEnd(r Run, ok bool, v Value) [document, budget]` | Ends evaluating an element of the run r, with its success ok and value v, before the parse resets its state if it failed: it adds the element's examined input and expectations to those of the enclosing call, and records the element if it matched. |
| `func runFinish(r Run) [document, budget]` | Records the run r of a repetition that matched, for the rest of this parse and the next one, unless it has fewer elements than the least a Document records, an element recovered an error, reached a `#missing` literal that failed to match or restored an insertion, or the repetition is seeded and a call in the run read the current result of a growth. |

## Action Expressions

The operators, member reads and built-in functions of action expressions over the operations of [Values](values.md), and the application of the action expressions of predicates and bindings.

| Declaration | Meaning |
|:--|:--|
| `func equal(l Datum, r Datum) (bool, bool)` | Applies == to l and r: it compares two ints, two strings or two bools, and any value with nil, which equals only nil, a box counting as the value it holds. It returns false for ok when the pair has no equality, which is every other pair. |
| `func index(l Datum, r Datum) (Datum, Fail)` | Returns element r of l, a list or a tuple (nil has no elements), with a box opened. It fails if l is another value, if r is not an int, and if r is not an index of l. |
| `func binary(op int, l Datum, r Datum) (Datum, Fail)` | Applies the binary operator that op indexes in the [binary operators](values.md#operators) to l and r. Ints combine with + - * / % and compare with < <= > >=, with 64-bit wraparound; / and % truncate toward zero, and a division by zero fails. Strings concatenate with + and compare with < <= > >= by code point. == and != apply equal and fail where it has no equality. [] is index. Any other operands fail. |
| `func unary(op int, x Datum) (Datum, Fail)` | Applies the unary operator that op indexes in the [unary operators](values.md#operators) to x: - negates an int, with wraparound, and ! negates a bool. Any other operand fails. |
| `func logic(op int, x Datum) (bool, Fail)` | Checks the operand x of the logical operator that op indexes in the [logical operators](values.md#operators), and returns it. An operand that is not a bool fails. The caller short-circuits: it evaluates the right operand of && only if the left is true and of \|\| only if it is false, and checks each operand it evaluates. |
| `func member(c Act, kind int, x Datum, name Name, field Name) (Datum, Fail)` | Reads the member name of x, whose kind is kind (see [Member Kinds](values.md#member-kinds)) and which reads the field or capture field. Start, End and Value of a node read its range and value; a capture of a node reads it with a box opened, nil if it did not match; a field reads what the value holds, and of a struct the zero value of the declared type of a field that is not set. A value that has no members, a capture of a struct and a field that a struct does not declare fail. |
| `func push(c Act, fn Name, v Datum) Fail` | Pushes v as the next element of the list or the tuple that the built-in function or literal fn makes in c: nil, a node, a list, a tuple or a struct as it is, and an int, a string or a bool as val.box makes it, with the build range. Any other value, such as a function, fails and pushes nothing. |
| `func items(fn Name, v Datum) (Reader, Fail)` | Returns a reader of the elements of v, an argument of the built-in function fn that takes a list: none for nil, and those of a list or a tuple. Any other value fails. It places no element: map, filter, foldl and foldr read each element at the step that counts it (reader.at, reader.fromEnd), and concat checks every argument, in order, before it pushes the elements of the first (act.pushAll), so that a failure leaves no work behind that no unit counted. |
| `func filterKeep(v Datum) (bool, Fail)` | Returns whether filter keeps an element for which its function returned v. A v that is not a bool fails. |
| `func length(x Datum) (Datum, Fail)` | The built-in function len: the length of a string in the position unit, of the range of a string node, and the number of elements of a list, a tuple or another node; nil has length 0. Any other value fails. |
| `func text(x Datum) (Str, Fail)` | The built-in function text: a string itself, the text that a string node or an error holds, the input of the range of any other node, and the empty string for nil. Any other value fails. |
| `func convert(t NodeType, x Datum) (Datum, Fail)` | The conversion `T{x}` to the named node type t: a string, tuple or list node, of a named node type or not, becomes a node of t. Any other value fails. |
| `func cover(n Obj, v Datum, first bool) bool` | Widens the range of the struct n, which an action expression is making, to cover the range of the field value v if v is a node, a list, a tuple or a struct, and returns whether n still has no node among its field values: first is whether it had none before, and the first node gives n its range. |
| `func made(c Act, n Obj, first bool)` | Finishes the struct n that c made of field values that cover has gone over: n takes the build range of c (act.span) if no field value is a node, and c records n. |
| `func hull(c Act, tuple bool, kids Seq) Obj` | Makes the tuple value, if tuple, or the list value of the elements kids in c, which it takes over, and gives it its range: the one that covers the ranges that the elements add (elem.span), and the empty range at the start of the build range of c (act.span) if none adds one. It counts no compute unit: the code that gathered the elements counts them. The value model does not show the range of a list or a tuple, but a struct that holds one covers it. |
| `func enter(c Act, e Elem) (int, int)` | Begins the evaluation of the body of a map or filter lambda for the element e: the build range of c (act.span) becomes the range that the element adds (elem.span), and stays as it is for an element that adds none. It returns the build range before, which act.setSpan restores after the body. |
| `func conforms(t FType, v Datum) bool` | Returns whether v is of the type t of a cast (see [Cast Types](values.md#cast-types)), a box counting as the value it holds. A list type takes a list value and a tuple type a tuple value, not the node of a repetition or a sequence; a node of a type takes a node whose value is of its element type. It takes a step (`seq.step`) for each element of a list or a tuple that it examines. |
| `func valueConforms(t FType, n Obj, shape int) bool` | Returns whether the value of the node n, whose shape is shape, is of the type t: a string node has a string, and a tuple node or a list node its elements as value. |
| `func elemsConform(t FType, n Obj) bool` | Returns whether every element of the list n is of the element type t of the list, taking a step (`seq.step`) for each element it examines; the type top takes every element and takes none. It places the elements that it examines and no other (`node.reader`). |
| `func tupleConform(t FType, n Obj) bool` | Returns whether the elements of the tuple n are of the element types of the tuple type t: as many, and each of its own type, taking a step (`seq.step`) for each element it examines. It places the elements that it examines and no other (`node.reader`). |
| `func predicate(t Action) bool` | Applies the action expression of a predicate to the context that `action.ctx` makes. It fails on the boolean false and on an action expression that fails, and holds on every other value. The value of an action expression is never a function. |
| `func bind(slot int, t Action) bool` | Binds the value of the action expression of a binding to the variable in slot. An action expression that fails fails the binding and binds nothing. The compiler has checked that the value fits the variable. The value of an action expression is never a function. |

## Specializations

A runtime prints a composition as its specialization for a set of features (see [Passes](passes.md#specialization)):
the printed function does what the composition does when each feature of the set is on and every other feature is off.
A runtime may print one composition for several sets, and the generated Go runtime prints the compositions for its
node and its typed values separately.

Each row lists, for one composition, the feature sets of the specializations that each runtime prints, in the
form of the [text form](printing.md#catalog-entries); `[]` is the specialization with every feature off. The engine's
row includes what its backends print into packages of their own.

| Composition | Generated Go, nodes | Generated Go, typed values | The engine | TypeScript |
|:--|:--|:--|:--|:--|
| firstCall | `[]` | `[]` | `[]` | `[]` |
| call | `[document, observe, missing, units]` | `[observe, missing, typed, units]` |  | `[missing, units]` |
| callMemo |  | `[observe, missing, typed, units]` |  |  |
| memoBegin |  | `[observe, missing, typed, units]` |  |  |
| memoEnd |  | `[observe, missing, typed, units]` |  |  |
| fastLookup | `[units]` |  |  |  |
| fastStore | `[units]` |  |  |  |
| fastLookupValue | `[units]` |  |  |  |
| fastStoreValue | `[units]` |  |  |  |
| fastThreshold | `[units]` |  |  |  |
| fastThresholdValue | `[units]` |  |  |  |
| grow | `[missing, units]` | `[missing, typed, units]` | `[missing, units]` | `[missing, units]` |
| thresholdCall | `[document, observe, units]` | `[document, observe, typed, units]` |  | `[units]` |
| threshold | `[document, observe, units]` | `[document, observe, typed, units]` |  | `[units]` `[document, observe, units]` |
| thresholdHit | `[document, observe, units]` | `[document, observe, typed, units]` |  |  |
| thresholdStore | `[document, observe, units]` | `[document, observe, typed, units]` |  |  |
| thresholdLeave | `[document, observe, units]` |  |  |  |
| thresholdBegin |  |  | `[document, missing, units]` |  |
| thresholdEnd |  |  | `[document, missing, units]` |  |
| invoke |  |  |  | `[]` |
| invokePlain |  |  |  | `[missing]` |
| observed | `[document, observe]` | `[observe, typed]` |  |  |
| observedPlain | `[document, observe]` | `[observe]` |  |  |
| unmemoized | `[missing]` |  |  | `[missing]` |
| memoized | `[document, observe, missing, units]` |  |  | `[document, observe, missing, units]` |
| document | `[document, units]` |  |  | `[document]` |
| callBegin |  |  | `[document, missing, units]` |  |
| callEnd |  |  | `[document, missing, units]` |  |
| engineCallDoc |  |  | `[document, missing, units]` |  |
| engineCall |  |  | `[document, missing, units]` |  |
| engineThresholdCall |  |  | `[document, missing, units]` |  |
| body | `[document, missing, units]` |  |  |  |
| tracked | `[document, observe]` |  |  |  |
| streamCommit | `[stream]` |  | `[stream]` | `[stream]` |
| streamEmit | `[stream, units]` |  | `[stream]` | `[stream, units]` |
| streamsIn | `[stream]` |  | `[stream]` | `[stream]` |
| expect | `[units]` |  | `[units]` | `[]` |
| mergeKept |  |  |  | `[]` |
| mergeExpected | `[units]` |  | `[units]` | `[]` |
| keep | `[units]` |  | `[units]` | `[]` |
| reset | `[missing]` | `[missing]` | `[missing]` | `[missing]` |
| skipTrivia | `[missing]` | `[missing]` | `[missing]` | `[missing]` |
| longest | `[missing, units]` | `[missing, units]` | `[missing, units]` | `[missing, units]` |
| operatorsParse | `[missing, units]` |  | `[missing, units]` | `[missing, units]` |
| operatorsLevel | `[missing, units]` |  | `[missing, units]` | `[missing, units]` |
| operatorsExpr | `[missing, units]` |  | `[missing, units]` | `[missing, units]` |
| operatorsNud | `[missing, units]` |  | `[missing, units]` | `[missing, units]` |
| operatorsParseTyped |  | `[missing, typed, units]` |  |  |
| operatorsLevelTyped |  | `[missing, typed, units]` |  |  |
| operatorsExprTyped |  | `[missing, typed, units]` |  |  |
| operatorsNudTyped |  | `[missing, typed, units]` |  |  |
| triviaBegin |  |  | `[missing, units]` |  |
| triviaEnd |  |  | `[missing, units]` |  |
| longestBegin |  |  | `[missing, units]` |  |
| longestNext |  |  | `[missing, units]` |  |
| longestStep |  |  | `[missing, units]` |  |
| nudBegin |  |  | `[missing, units]` |  |
| nudPrefix |  |  | `[missing, units]` |  |
| nudRhs |  |  | `[missing, units]` |  |
| nudNext |  |  | `[missing, units]` |  |
| nudOperand |  |  | `[missing, units]` |  |
| exprBegin |  |  | `[missing, units]` |  |
| exprStart |  |  | `[missing, units]` |  |
| exprLoop |  |  | `[missing, units]` |  |
| exprLed |  |  | `[missing, units]` |  |
| exprRhs |  |  | `[missing, units]` |  |
| activationBegin |  |  | `[missing, units]` |  |
| activationEnd |  |  | `[missing, units]` |  |
| memoAdvance | `[document, units]` `[document]` |  | `[document, units]` `[document]` | `[document]` |
| runStart | `[document, units]` |  | `[budget, document]` | `[document, units]` |
| runMore | `[document, units]` |  | `[budget, document]` | `[document, units]` |
| runReplay | `[document, units]` |  | `[budget, document]` | `[document, units]` |
| runPrefix | `[document, units]` |  | `[budget, document]` | `[document, units]` |
| runResync | `[document, units]` |  | `[budget, document]` | `[document, units]` |
| runTail | `[document, units]` |  | `[budget, document]` | `[document, units]` |
| runTake | `[document, units]` |  | `[budget, document]` | `[document, units]` |
| runBegin | `[document, units]` |  | `[budget, document]` | `[document, units]` |
| runEnd | `[document, units]` |  | `[budget, document]` | `[document, units]` |
| runFinish | `[document, units]` |  | `[budget, document]` | `[document, units]` |
| equal | `[]` | `[]` | `[]` | `[]` |
| index | `[]` | `[]` | `[]` | `[]` |
| binary | `[]` | `[]` | `[]` | `[]` |
| unary | `[]` | `[]` | `[]` | `[]` |
| logic | `[]` | `[]` | `[]` | `[]` |
| member | `[]` | `[]` | `[]` | `[]` |
| push | `[]` | `[]` | `[]` | `[]` |
| items | `[]` | `[]` | `[]` | `[]` |
| filterKeep | `[]` | `[]` | `[]` | `[]` |
| length | `[]` | `[]` | `[]` | `[]` |
| text | `[]` | `[]` | `[]` | `[]` |
| convert | `[]` | `[]` | `[]` | `[]` |
| cover | `[]` | `[]` | `[]` | `[]` |
| made | `[]` | `[]` | `[]` | `[]` |
| hull | `[]` | `[]` | `[]` | `[]` |
| enter | `[]` | `[]` | `[]` | `[]` |
| conforms | `[]` | `[]` | `[]` | `[]` |
| valueConforms | `[]` | `[]` | `[]` | `[]` |
| elemsConform | `[]` | `[]` | `[]` | `[]` |
| tupleConform | `[]` | `[]` | `[]` | `[]` |
| predicate | `[]` | `[]` | `[]` | `[]` |
| bind | `[]` | `[]` | `[]` | `[]` |
