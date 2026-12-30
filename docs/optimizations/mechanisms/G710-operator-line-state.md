<!-- generated:facts -->
# G710: Operator Line State

- **Classification**: optimization ([design record 080](../../design/records/080-optimization-management.md))
- **Path scope**: Operators Rules of generated Go parsers with a line that sets no cut, binds no variable, recovers nothing or captures nothing
- **An eligible subset, named under Scope, of**: Go Node, Go recognizer, typed Go

| Control | Kind | Default | Profiles | State | Backends | Record |
|:--|:--|:--|:--|:--|:--|:--|
| `operator-line-state` | setting (backend) | on | speed on, memory on, size on | adopted (speed, memory, size) | Go Node, Go recognizer, typed Go | [254](../logs/254-operator-line-state.md) |
<!-- /generated:facts -->

A line of an Operators Rule can change more than the position: it can set the cut flag, bind variables, recover errors
and write captures. Most lines do none of it. This mechanism leaves out the code that saves, restores and passes on a
kind of state where no line that the code runs can change it.

## Mechanism and Invariants

Four facts hold or fail for each line, and for the trivia, independently: it cuts, it binds a variable, it recovers an
error or inserts a token, and it writes a capture. They come from the effects of its body, which include what the rules
it calls recover or insert, since that outlasts the call. A line whose captures cannot be excluded, such as one with
frames for the elements of a repetition, counts as writing captures.

- A function that runs lines without cuts does not clear, read or restore the cut flag for them.
- One whose lines bind no variable does not save the environment, and one whose lines recover nothing does not take the
  recovered errors out of the parser and put them back.
- A line without captures runs in no frame of its own, and a backtracking point after it undoes no captures.
- With [G700](G700-returned-operator-outcomes.md), the match of an operator is its operator, start and end, and its
  frame and value where an operator has them, instead of a record of all state.

Leaving out the save and the restore of what nothing changed changes no result, error, expectation, compute unit or
memory count.

## Scope

Operators Rules of generated Go parsers that run through functions of their own
([G550](G550-operators-rules-printed-per-rule.md)), in the Node, recognizer and typed tables, where some line or the
trivia lacks a kind of state.

## Controls and Measurements

The setting `operator-line-state` is on in every profile. With it off, the functions treat every line as one that can
change all state. Record 254 counts instructions on every benchmark grammar; no time separates it from `rule-ends` and
`returned-operators`.

## Evidence and Implementation

Record [254](../logs/254-operator-line-state.md). Source owners: `StaticLine.Lacks` in internal/ir/code/exec/compose,
and the judgement in the step `go-operators` of the Go backend.

[Optimization Catalog](../README.md)
