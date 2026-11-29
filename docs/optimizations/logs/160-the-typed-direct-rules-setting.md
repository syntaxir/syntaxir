# 160. The Typed-Direct-Rules Setting

- **Status**: Adopted
- **Date**: 2026-11-29
- **Mechanisms**: [A060](../mechanisms/A060-direct-typed-output-construction.md)
- **Flags**: `typed-direct-rules`
- **Decides**: `typed-direct-rules` adopted

## Problem and Mechanism

A typed entry point of a generated Go parser builds the values of its rule directly with the typed library when every
value of the rule has a Go type of its own ([direct typed output](../mechanisms/A060-direct-typed-output-construction.md)).
Otherwise it parses with the Node rules and converts the result. The direct route had no control. The internal option
that made every entry point convert was a test option, not a setting, so the route could not be compared or bisected
from the same source within a profile.

The setting `typed-direct-rules` is that control. With it off, every typed entry point converts the Node result of its
rule. The parser then has no typed table, and a typed-only parser keeps its Node rules for the conversion. The choice
is made when the tables of the parser are decided, before any table is built, because it fixes which tables the parser
has and whether a typed-only parser needs its Node rules. Each typed rule that an entry point enters is one site,
labeled by the rule's name. The default start rule comes first: `ParseValue`, a typed Document and the default case
of `ParseRuleValue` enter it, and they share its decision. Each other start rule follows, in declaration order. So a
bisection can turn the direct route off for a single rule.

Both routes run the same Core IR, so results, errors and compute units are the same, also on every edit of a typed
Document. The memory figures of the Document statistics follow the values each route keeps.

## Reproduction

The deterministic figures come from the settings part of the metrics on `5af9f4476` plus this change (Go 1.27.1,
Apple M3 Max):

```sh
go run ./bench/metrics collect -parts settings -o settings.txt
go test -run 'TestTypedDirectRules' ./internal/backend/codegen/golang/print
go test -tags sxir_long -run 'TestBackendClaims$/typed-direct-rules' ./internal/testing/opttest
```

For each profile, the part generates the ten language grammars of `testdata/grammars` and the witness `text-compare`
twice: once with the profile's own values and once with `-no-opt typed-direct-rules`. It records the variant's value
minus the profile's. The tests of the Go printer check that the parser generated with the setting off is the parser of
the conversion route byte for byte, in the typed, typed-only, Document and recognition modes, and that a bisection
turns the direct route off one rule at a time in the order of the decisions. The backend-claims test checks that the
setting changes the parser of its witness. The generated parsers with the setting off also gave the results, errors
and units of the direct parsers on every case of the corpus of the generator tests: 67,066 batch parses and 77,859
Document edits, with no difference.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Time | — | Not measured. Parse time needs a measurement window, and the next window times the setting. Record 048 measured the direct route at 9.9 to 7.7 ms for JSON and 10.0 to 8.0 ms for XML `ParseValue` |
| Allocations, bytes allocated | The inputs of the language-grammar matrix, every API | With the setting off, `ParseValue` makes 60,778 more allocations and 14.8 MB more for `csv`, 63,402 and 19.9 MB for `json` and 63,479 and 19.3 MB for `xml`. The other grammars make 31 to 257 more allocations but 87 to 382 KB fewer bytes. `Parse` and recognition are unchanged |
| Retained memory | `ParseValue` | 0.29 MB (`golang`) to 3.86 MB (`xml`) less with the setting off on every grammar, with 29,867 to 31,170 more objects for `csv`, `json` and `xml` and at most 76 more elsewhere. The direct route keeps fewer, larger objects; which part of its storage holds the difference is not attributed |
| Generated Go source | All eleven grammars | With the setting off, 5.5 KB (`cue`) to 564 KB (`duckdb`) larger for the typed-only grammars, which keep their Node rules, and 8.7 KB (`csv`) to 211 KB (`yaml`) smaller for the others, which drop their typed table |
| Stripped Go binary | All eleven grammars | 31 KB (`cel`) to 1.50 MB (`duckdb`) larger for the typed-only grammars and 118 KB (`csv`) to 515 KB (`yaml`) smaller for the others with the setting off |
| Generated TypeScript source | All eleven grammars | Unchanged; the setting applies to typed Go only |
| Compile steps | All eleven grammars | 1,935 (`csv`) to 496,987 (`duckdb`) fewer steps with the setting off |

The figures are those of the `speed` profile. The `memory` and `size` profiles give figures of the same sign and size.

## Decision

Adopted in every profile, where it stays on. With it off, a parser that keeps its Node rules allocates the Node tree
and the conversion of it, which costs `csv`, `json` and `xml` about 60,000 allocations and 15 to 20 MB per input set,
and a typed-only parser grows by its Node rules, up to 1.5 MB of binary for `duckdb`. It costs the direct route the
typed table of a parser that keeps its Node rules, more compile steps, and more retained memory: 0.29 to 3.86 MB on
the measured inputs. The retained memory is the axis of the `memory` profile, so the setting stays on there only
until the cause of the difference is attributed and parse time is measured; both may revisit the value of that
profile.
