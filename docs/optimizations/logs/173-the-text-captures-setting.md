# 173. The Text-Captures Setting

- **Status**: Rejected
- **Date**: 2026-12-04
- **Mechanisms**: none; text captures, once M200, are an implementation design ([Text Captures](../../design/implementation/text-captures.md))
- **Flags**: `text-captures`
- **Result**: Which of a rule and its value-free twin a call evaluates is part of the units the specification defines, so it cannot depend on a backend setting; the specification now defines text captures, whose calls evaluate the twin on every backend
- **Revisit when**: The specification no longer gives a rule and its twin memo entries of their own, or no longer defines text captures as places whose call's value is not used

The candidate is kept as the signed tag
[`attempt/text-captures-setting`](https://github.com/syntaxir/syntaxir/tree/attempt/text-captures-setting).

## Problem and Mechanism

The XML grammar compares the name of an end tag with the name of its start tag,
`"</" e:name {text($e) == text($n)}`, and reads `$e` nowhere else. The typed parser still builds the
string node of `name` for each end tag, converts it to the named type `Name` and keeps it in a cell of
its match chunks, only for the predicate to take its text.

The front end and the build of the Core IR mark, whatever the settings, the captures that their rule
reads only as text and that call a rule whose value is a string node of exactly its match
([text captures](../../design/implementation/text-captures.md)). The candidate added the backend
setting `text-captures`, the typed Go backend's choice of the text slots that its typed tables hold
as ranges. With it on, the typed Go function of an ordinary parse called the value-free twin of the
rule there and held the range of the match in two integer variables, which the predicate read as
text; it allocated nothing for the capture. With it off, and in Documents, observed parses and every
other backend, the call evaluated the rule and the capture held its node. Each text slot, the
captures of one name of a rule, was one site, labeled by the rule and the name.

## Why It Is Not a Setting

A rule and its twin count as two rules, with memo entries of their own
([Evaluations of Rules](../../../spec/runtime/parsing.md#evaluations-of-rules)), and which of the two
a call evaluates decides which entries it uses and so the compute units of a parse that memoizes the
rule. In the parses where the setting acted, the rules that text captures call are never memoized,
so the units were equal with the setting on and off. But the specification had to name a setting of
one backend in its rules of evaluation, and the same capture called the rule in a Document, which
memoizes it, and the twin in an ordinary typed parse. A value nobody reads is not built, so the twin
is the normative call: the specification now defines text captures, whose calls evaluate the twin of
the rule in every parse on every backend, the capture's value being the rule's value built from the
match. Holding the range instead of that value is an implementation design of the typed Go
functions, with no control.

## Reproduction

The tests below ran on the candidate:

```sh
go test -run 'TestTextCaptures' ./internal/frontend/elaborate
go test -run 'TestTextCaptures|TestOptimizationDisabledUnits/text-captures' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestBackendClaims$/text-captures' ./internal/testing/opttest
```

The build test checked which captures of the text-captures corpus case become text captures: the
start and end tags, a case-insensitive keyword, a quoted string of a declared string node type, a
capture in a positive lookahead, one in an alternative and two of one name in two alternatives, and
none that is read as a node, calls a rule with an action or a rule that calls another, or shares its
name with such a capture; that no decision of the build changes the marks; and that every build
numbers the rules and their twins alike. The bisection test checked that the backend asked about
each text slot once, in the order of the rules and of the slots in each body, labeled by the rule and
the name. The units test compared the generated Go parsers, Node and typed, with the setting on and
off, with the engine on that case, whose inputs include one where an alternative that sets no range
restores it: results, expectations and units. The backend-claims test checked that the setting
changed the typed parser of that case and no other backend's parser.

The time was measured with the `go` part of `cmd/timed` of the bench repository (`e00bdde`) in a
measurement window on an Apple M5 Max on AC power, 20 interleaved rounds with an A/A arm:

```sh
go run ./cmd/timed -main <checkout> -parts go -rounds 20 -head <commit> -base <parent> -bench 'BenchmarkParse/(XML|JSON)/generated_ast$'
```

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Compute units, results, expectations | The text-captures corpus case | Equal with the setting on and off, and equal to the engine |
| Allocations | Typed `ParseValue` of the XML benchmark input | 3,225,720 B and 192 allocations per parse without the setting; 2,848,879 B and 184 with it (−11.7% bytes); the match chunks shrink from 1.70 MB to 1.33 MB per parse |
| Time | Typed `ParseValue` of the XML and JSON benchmark inputs (`BenchmarkParse/{XML,JSON}/generated_ast`), the commit of this record against its parent | XML 3.7% faster: ratio 0.9625, 95% interval [0.9583, 0.9690], p < 0.001, row A/A 1.0016. JSON, whose grammar has no text captures: no difference (0.9997, [0.9967, 1.0029]), row A/A 0.9997. A/A geomean 1.0007, accepted; 20 rounds |

The measurements above are of the candidate, and remain what the range form of the typed Go
functions saves.

## Decision

Adopted in every profile on 2026-12-04, then withdrawn as a setting: which of a rule and its twin a
call evaluates cannot depend on a backend setting (Why It Is Not a Setting). Text captures are
classified as an implementation design, with no control. The specification defines them, every
backend calls the twin, and the tests compare every backend with the engine on the text-capture
cases, with and without missing-token insertion, and on Document sessions, typed ones included.
The typed Go functions of ordinary parses keep the range form whose time and allocations are
measured above.
