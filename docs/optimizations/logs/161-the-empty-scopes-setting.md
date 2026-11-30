# 161. The Empty-Scopes Setting

- **Status**: Adopted
- **Date**: 2026-11-30
- **Mechanisms**: [A270](../mechanisms/A270-shared-empty-capture-frame.md)
- **Flags**: `empty-scopes`
- **Decides**: `empty-scopes` adopted

## Problem and Mechanism

A scope without capture slots needs no frame storage: nothing writes its frame, so every backend gives all such
frames one shared empty frame ([shared empty capture frame](../mechanisms/A270-shared-empty-capture-frame.md)). The
sharing had no control. It could be neither measured on its own nor bisected when a frame misbehaved.

The setting `empty-scopes` is that control. The build of the Core IR decides it for each scope without slots that
opens a frame: a rule whose calls go through the call protocol, an Operators Rule line, and a repetition whose
elements have a scope of their own. A plain rule opens no frame and the skip of an Operators Rule runs in the frame of
the line it precedes, so neither is a site. With the setting off at a site, the Core IR marks the scope fresh
(`FreshFrame`), and each evaluation of it opens a frame of no slots of its own. Each site is labeled by the rule and
the part of the rule: the rule's name for its own scope, `rule/lineN` for the Nth line of an Operators Rule, operand
lines first, and `rule/repeatN` for the Nth repetition with a scope of its own, in the order the build meets them. A
bisection can turn the sharing off for one scope.

A frame of no slots is never read or written, so both forms give the same results, errors and compute units on every
backend, also on every edit of a Document. They differ only in the memory a parse allocates.

## Where the Choice Is Made

The choice is made when a parser is built or printed wherever the code that opens the frame belongs to one scope:

- The generated Go and TypeScript parsers call the library's fresh frame instead of a new frame of no slots for the
  element of a marked repetition, and so does the invocation of a marked typed Go rule. An unmarked scope prints the
  call it printed before, so the default output is byte-identical. A function that keeps its captures in locals
  instead of a frame opens none, so the mark does not reach it.
- The Go rule table gives a marked rule the flag `RuleFreshFrame` in its compact form, which the library reads when it
  builds the table, and the TypeScript table sets its field of the same name; an Operators Rule line names the field only
  when it is set. The marks are data, so they add no code to the init function of a parser.

The mark is read while the parser runs where one function opens the frames of many scopes. Each reads it only for a
scope without slots, after the test of the slot count that it made before:

| Where | Reason |
|:--|:--|
| The call protocol of the generated libraries (`invoke`, and the Operators Rule passes for lines) | One library function invokes every rule and matches every line, so the table entry carries the mark. The entry is loaded there anyway for the slot count |
| The call protocol of the engine (`InvokeBegin`) and the Operators Rule passes | The closure engine and both VMs share the run-time program's call protocol, which opens the frame from the rule's or the line's scope, which carries the mark |
| The repetition of the closure engine | One closure body serves every repetition with a scope of its own. Choosing the constructor when the closure is built would cost an indirect call per element, or a second copy of the repetition closures |
| `NEWFRAME` of the VMs | One instruction opens the frames of every scope; it opens the frame of its scope table entry, which carries the mark |
| The resumed repetition of a Document parse in the engine | It opens each element's frame from the scope of its run site |

## Reproduction

The deterministic figures come from the settings part of the metrics on this change (Go 1.27.1, Apple M3 Max):

```sh
go run ./bench/metrics collect -parts settings -o settings.txt
go test -run 'TestBuildSettingsKeepTheEngines/empty-scopes' ./internal/testing/opttest
go test -tags sxir_long -run 'TestBackendClaims$/empty-scopes' ./internal/testing/opttest
go test -run 'TestEmptyScopesAllocations' -v ./internal/testing/opttest
```

For each profile, the part generates the ten language grammars of `testdata/grammars` and the witness `text-compare`
twice: once with the profile's own values and once with `-no-opt empty-scopes`. It records the variant's value minus
the profile's. With the setting off, the closure engine and both VMs give the same results, units and Document
statistics as with it on, for every case of the corpus of the backend-claims test, and the generated Go and
TypeScript parsers match the engine with it off. The backend-claims test checks that the setting changes the parser of
its witness on every backend.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Time | — | Not measured. Parse time needs a measurement window, and the next window times the setting |
| Allocations, bytes allocated | The inputs of the language-grammar matrix, every API | With the setting off, `ParseValue` makes 2 more allocations and 13.6 KB more for `duckdb`, `golang`, `python` and `typescript`; `Parse` and recognition make 2 more and 6.5 KB more for `yaml`, and recognition 52 more and 334 KB more for `xml`. The other grammars and APIs are unchanged. The generated libraries take frames from slabs, so the extra frames cost a slab now and then, not an allocation each |
| Retained memory | `ParseValue` | No difference beyond the part's noise (at most ±160 bytes and ±3 objects, in both directions) |
| Generated Go source | All eleven grammars | 80 bytes (`json`) to 4,100 bytes (`duckdb`) larger with the setting off, for the flags in the rule table and the calls at the repetitions; `csv` and `text-compare` unchanged |
| Stripped Go binary | All eleven grammars | Unchanged, but 16 bytes smaller for `xml` and `yaml` |
| Generated TypeScript source | All eleven grammars | 88 bytes (`json`) to 4,564 bytes (`duckdb`) larger with the setting off; `csv` and `text-compare` unchanged |
| Compile steps | All eleven grammars | Unchanged |

The `speed` profile, setting off minus the profile. The `memory` and `size` profiles give the same figures.

A mark is a flag of the rule table, not a statement of the init function of the parser. When the marks were statements,
the 157 of them in the `typescript` parser took its init function past the size beyond which the Go compiler inlines
less, and its binary changed by 214,656 bytes with the setting for that reason alone.

The engines share the empty frame in the same way. On an input of 400 copies of `a+(a+a)+a;bbb;` for a grammar with an
Operators Rule and a left-recursion leader, the closure engine makes 2,882 allocations with the setting off and 2,853
with it on, the recursive VM 23,241 and 23,212 and the iterative VM 23,272 and 23,243, with the same results and units.

## Decision

Adopted in every profile, where it stays on. With it on, every backend allocates no more, the generated sources are
smaller, and compile steps are equal. The cost of the setting on is nil on these axes; what it buys is the few frames
of no slots that a parse would otherwise allocate. The control stays for bisection and for measuring the sharing.
