# Parsing a Prefix

`Parser.Parse` requires its start rule to consume the complete supplied input.
The `ParsePrefix` method of the bytecode parser, `vm.Parser`, selects a start rule for one call (an empty name selects
the grammar's default start rule) and returns its successful
endpoint without imposing an additional end-of-input check. This is useful
when a larger document contains a contiguous fragment described by another
rule.

## Values and Consumption

`compiler.Compile` returns a `runtime.Parser`, whose concrete type is `*vm.Parser`; assert it to call `ParsePrefix`.
`vm.LoadParser` returns a `*vm.Parser` directly.

<!-- example: program main.go -->
```go
package main

import (
    "fmt"
    "log"

    "syntaxir.dev/sxir/pkg/compiler"
    "syntaxir.dev/sxir/pkg/grammar"
    "syntaxir.dev/sxir/pkg/runtime/vm"
)

func main() {
    compiled, err := compiler.Compile(grammar.FromString("grammar.sxir", `
@start(default)
rule main = value $$
@start
rule value = x:"é😀" "!" => $x
`), compiler.WithStart("main"))
    if err != nil {
        log.Fatal(err)
    }
    parser := compiled.(*vm.Parser)

    source := "before:é😀!remaining"
    start := len("before:") // Byte offset of a contiguous fragment.
    result, err := parser.ParsePrefix("value", source[start:])
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(result.Consumed, result.ConsumedBytes)
    fmt.Println(source[start+result.ConsumedBytes:])
}
```

```text
3 7
remaining
```

`PrefixResult.Node` is the selected rule's value. `Consumed` is the successful
cursor in the selected parser `Unit`, defaulting to code points.
`ConsumedBytes` is the endpoint in the original UTF-8 bytes of the supplied
input. Malformed UTF-8 bytes each count as one replacement code point, while
the byte endpoint still refers to the original source.

The example's action returns only `é😀`, but the rule consumes the following
`!` too. The consumption fields come from the parser cursor, independently of
`Node.Start()` and `Node.End()`. Actions can return nil, and recognition builds no
node. Neither implies that parsing failed or consumed zero input. A nullable
rule can succeed with zero consumption.

All node spans, action positions and syntax-error positions remain local to the
supplied input. Add the fragment's starting byte offset to `ConsumedBytes` to
obtain the consumed endpoint in the complete source. To translate a code-point
node span, first convert that local span to source bytes; adding a byte base
directly to a code-point span gives incorrect coordinates for multibyte text.
With `WithUnit(input.Bytes)`, node spans and both consumption fields use bytes.

## Recovery and Failure

Recovered success returns both the result and the existing `SyntaxErrors`
error, just as whole-input parsing returns a node alongside recovered errors.
Inspect the error type before discarding a recovered result:

```go
result, err := parser.ParsePrefix("value", input)
var recovered value.SyntaxErrors
switch {
case err == nil:
    // Successful prefix; use result and its consumption fields.
case errors.As(err, &recovered):
    // Recovered success; use result and report the recovered diagnostics.
    for _, diagnostic := range recovered {
        fmt.Println(diagnostic)
    }
default:
    // Unrecovered syntax failure or fatal error; result is the zero value.
}
```

This snippet needs the standard `errors` package. A prefix parse recovers only when the rule does not match the
input without recovery, so a fragment that matches is returned as it is. With `WithMissingTokens`, an
insertion of a `#missing` literal is a recovered error in the same way, and the
consumption fields stop before it, since an insertion consumes no input. A
failure after an earlier recovery still returns a zero result, and so does a
parse that exhausts the missing-token limit, with the error of the [strict pass](recovery.md#when-recovery-runs). No speculative endpoint is exposed on
failure. A zero result by itself cannot distinguish failure from a successful
zero-width rule returning nil; use the error.

## Options and Boundaries

`ParsePrefix` accepts the options for position units, backends, recognition, tracing, nesting limits, context and
compute limits. It does not change the start rule of the parser, and it can run concurrently on one parser. Two things
catch people out:

- An explicit `$$` still sees the end of the entire string you supplied. To confine it to a fragment, slice both the
  beginning and the end of the fragment before calling `ParsePrefix`.
- With a positive `WithMissingTokens` limit, a rule that ends in a `#missing` literal, and does not match the fragment
  without it, inserts it where the fragment ends: `rule stmt = name ";" #missing` takes `ab` as a statement with an inserted `;` instead of failing. Leave the
  limit at zero when the end of the input must not complete a construct.

The complete rules are in [Prefix Parsing](../../spec/runtime/parsing.md#prefix-parsing).

## Related Topics

- [Running Parsers](running-parsers.md): start rules and the whole-input `Parse`.
- [Position Units](position-units.md): the unit of the consumption fields.
- [Prefix Parsing](../../spec/runtime/parsing.md#prefix-parsing): the complete rules.
