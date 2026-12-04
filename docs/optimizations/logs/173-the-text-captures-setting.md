# 173. The Text-Captures Setting

- **Status**: Adopted
- **Date**: 2026-12-04
- **Mechanisms**: [M200](../mechanisms/M200-text-captures.md)
- **Flags**: `text-captures`
- **Decides**: `text-captures` adopted

## Problem and Mechanism

The XML grammar compares the name of an end tag with the name of its start tag,
`"</" e:name {text($e) == text($n)}`, and reads `$e` nowhere else. The typed parser still builds the
string node of `name` for each end tag, converts it to the named type `Name` and keeps it in a cell of
its match chunks, only for the predicate to take its text.

The setting `text-captures` makes the build mark the captures that their rule reads only as text and
that call a rule whose value is a string node of exactly its match
([text captures](../mechanisms/M200-text-captures.md)). The typed Go function of an ordinary parse
calls the value-free twin of the rule there and holds the range of the match in two integer
variables, which the predicate reads as text; it allocates nothing for the capture. The front end and
the build mark the text captures whatever the settings, so the Core IR that every backend reads is the
same with the setting on and off; the setting is the typed Go backend's choice of the text slots that
its typed tables hold as ranges. Each text slot, the captures of one name of a rule, is one site,
labeled by the rule and the name.

## Reproduction

```sh
go test -run 'TestTextCaptures' ./internal/frontend/elaborate
go test -run 'TestTextCaptures|TestOptimizationDisabledUnits/text-captures' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestBackendClaims$/text-captures' ./internal/testing/opttest
```

The build test checks which captures of the text-captures corpus case become text captures: the
start and end tags, a case-insensitive keyword, a quoted string of a declared string node type, a
capture in a positive lookahead, one in an alternative and two of one name in two alternatives, and
none that is read as a node, calls a rule with an action or a rule that calls another, or shares its
name with such a capture; that no decision of the build changes the marks; and that every build
numbers the rules and their twins alike. The bisection test checks that the backend asks about each
text slot once, in the order of the rules, labeled by the rule and the name. The units test
compares the generated Go parsers, Node and typed, with the setting on and off, with the engine on
that case, whose inputs include one where an alternative that sets no range restores it: results,
expectations and units. The backend-claims test checks that the setting changes
the typed parser of that case and no other backend's parser.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Compute units, results, expectations | The text-captures corpus case | Equal with the setting on and off, and equal to the engine |
| Allocations | Typed `ParseValue` of the XML benchmark input | 3,225,720 B and 192 allocations per parse without the setting; 2,848,879 B and 184 with it (−11.7% bytes); the match chunks shrink from 1.70 MB to 1.33 MB per parse |
| Time | — | Not measured yet; the next measurement window times the setting |

## Decision

Adopted in every profile. The setting keeps the units, results and errors of every parse, and only
replaces the node that a call builds for a capture read as text with the range of the match.
