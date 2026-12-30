# Typed Values in Generated Go

With `-types` (`Types` of `compiler.GoConfig`), the generated package also gets a subpackage, `types`, that defines a Go type for each type of the
grammar, and a function that returns the result as values of those types. This guide describes those types and functions; the rest of
the generated package is in [The Generated Go API](generated-go-api.md).

## The Generated Functions

```go
// ParseValue parses the input like Parse and returns the result as typed values.
func ParseValue(input string, opts ...ParseOption) (T, error) // T: the Go type of the start rule's type
func ParseRuleValue(name, input string, opts ...ParseOption) (any, error)
```

## An Example

For a JSON grammar whose start rule has the type `Value`:

```sxir
type Object = { Members []Member }
type Member = { Key Text; Value Value }
type Array = { Elements []Value }
type Text = { Value string }
type Value ~ Object | Array | Text

@start
rule main Value = ws v:value ws $$ => $v
rule value Value = object / array / string / number
rule object Object = "{" ws ms:members? ws "}" => Object{Members: concat($ms)}
rule members = (
    first:member rest:(-ws -"," -ws m:member)*
) => concat(list($first), map($rest, (r) => r.$m))
rule member Member = k:string ws ":" ws v:value => Member{Key: $k, Value: $v}
rule array Array = "[" ws es:elements? ws "]" => Array{Elements: concat($es)}
rule elements = (
    first:value rest:(-ws -"," -ws v:value)*
) => concat(list($first), map($rest, (r) => r.$v))
rule string Text = "\"" s:([a-z ]* #atomic) "\"" => Text{Value: text($s)}
rule number Text = n:([0-9]+ #atomic) => Text{Value: text($n)}
rule ws = [ \t\r\n]*
```

the types, in the package `jsonparser/types` (the file `types/types.go`), are:

```go
type Text struct {
	Span
	Value string
}

type Member struct {
	Span
	Key   *Text
	Value Value
}

type Object struct {
	Span
	Members []*Member
}
// ... Array likewise

// Value is the join type Value ~ Object | Array | Text.
type Value interface{ isValue() }

```

and `jsonparser.ParseValue` returns a `types.Value`. A type switch replaces the field lookups and kind checks of `Node`:

```go
v, err := jsonparser.ParseValue(`{"name": "sxir", "tags": ["peg", "go"], "stars": 42}`)
if err != nil {
	log.Fatal(err)
}
for _, m := range v.(*types.Object).Members {
	switch x := m.Value.(type) {
	case *types.Array:
		fmt.Println(m.Key.Value, "array of", len(x.Elements))
	case *types.Text:
		fmt.Println(m.Key.Value, "text", x.Value)
	}
}
```

```text
name text sxir
tags array of 2
stars text 42
```

## Mapping Grammar Types to Go

Where the table says a grammar with `#missing`, it also means a grammar that only names the type `missing`: its values
have that type, though it inserts nothing.

| Grammar type | Go type |
|:--|:--|
| `int`, `string`, `bool` | the same |
| struct type `T` | `*T`: the same fields, plus an embedded `Span` (`input.Span` of package `runtime/input`, the range [Start, End) in the parse's position unit, as two int32 positions; `Range()` returns them as ints) |
| `node[T]`: what a literal, class, `.`, `#atomic` or an action-free rule matches | `*TNode[T']`: `Value` and `Span`, in that order, with `T'` the Go type of `T`; `*TNode[string]` for text |
| tuple `(A, B, ...)` | `TupleN[A', B', ...]`: the fields `E0`, `E1`, ... |
| unit `()` | `Unit` |
| `error` (left by `#recover`) | `*Error`: `Span` and `Message`; in a grammar with `#missing`, `ErrorValue` |
| `missing` (a token that `#missing` inserted) | `*Missing`: `Span`, `Expected` and `Message` |
| `error` in a grammar with `#missing` | `ErrorValue`: an interface that only `*Error` and `*Missing` implement, so a type switch tells a skipped range from an inserted token; a struct that embeds `*Error` or `*Missing` satisfies it too, as with any Go interface sealed by a method |
| join `U ~ A \| B` of struct types, node types, `error` and `missing` | an interface `U`, implemented by `*A`, `*B` and `*Error` (and `*Missing` in a grammar with `#missing`; and by every `*TNode` if a member is an unnamed node type); a node converts to the member of its name, or to the unnamed node member of its kind (string, tuple or list) |
| join of node types written in place, for example `*(If \| Block)`, `*(Block \| error)` or `*(Item \| node[[]Item])` | an interface named after its members in the order of their first spelling in the file, `IfOrBlock`, `BlockOrError` for one member and `error`, or `ItemOrItemListNode`; it is implemented like the interface of an alias. The same members in any order share it, a join that an alias declares is that alias, and a join with a list or a scalar member, or with no struct or named node type member, stays `any`. Two different sets that get the same name, or a grammar type with that name, are a generation error |
| `[]T` | a slice; an empty list is an empty slice, not `nil` |
| `*T` | `*int`, `*string` or `*bool` for basic types; otherwise the Go type of `T`, `nil` when absent |
| `_`, joins with basic members or members that are not declared node types | `any`, holding the converted value |
| alias `Alias ~ T` | a Go alias to the value type of `T`; for example, `Alias ~ Word` becomes `type Alias = *Word` |

## Details

- **Names.** Go types have the names of the grammar types. They live in the package `types`, apart from the names
  `parser.go` and `api.go` declare, so a grammar type may be called `Node`, `Parse` or `Walk`. The package also declares
  `TNode`, `Error`, `SXIRHooks` and, where the grammar uses them, `Unit`, `TupleN`, `SXIRNodeTypes`, `Missing` and
  `ErrorValue` (with `#missing`), and the constant `SXIRSchema_<digest>` that ties the parser to this package: a grammar type
  with one of these names is an error. A field named `Span`, like a field or method of `Span` or like a method of the typed
  values (`Span`, `Start`, `End`, `Range`, `TName`, ...) gets a trailing underscore, so `Start` and `End` always read the
  span.
- **Values without spans.** Generated with `-opt spanless-values`, the values a parser returns carry no input range:
  a struct has no embedded `Span`, a node is a `TNode[T]` with only its `Value`, and the tuple and list nodes have
  none either: they keep their range only while the parse runs. `Error` and `Missing` keep theirs. Actions are
  unchanged: `.Start`, `.End` and `text()` read ranges as before, and the parser keeps a range only where an action can read one.
  A string node whose `len` an action takes keeps the width of its range, so `len` stays constant in time. A value that needs its position says so in the
  grammar (`Pos int = $x.Start`). The option is off by default and chosen at generation time; the values equal those of
  the ordinary parser with the ranges removed. See [Values Without Spans](../../spec/runtime/generated-parsers.md#values-without-spans).
- **Field order of `TNode`.** `TNode[T]` declares `Value` before `Span`, so a span-free node is a prefix of it. A program
  that builds a `TNode` with an unkeyed literal must use keyed fields or the new order, and the JSON encoding of a node
  lists `Value` before `Start` and `End`. Parsers generated before this order must be regenerated: the library protocol
  changed, so a mismatched parser fails to build.
- **Aliases.** Every declared alias is exported, including chained, scalar, optional, list and node aliases. Node
  joins with the same normalized representation share one generated interface; additional names are Go aliases
  to it. Aliases preserve assignment compatibility and add no new runtime value kind. Regenerate existing parsers
  to receive previously omitted alias names.
- **Errors.** `ParseValue` returns the errors of `Parse`. After `#recover`, an `Error` in a list of a join type stays
  in the list as `*Error`; where a struct type is expected it becomes `nil` (it is among the returned
  `SyntaxErrors` anyway). With `WithMissingTokens`, the typed parses insert the tokens that `Parse` inserts, and
  each inserted token is a `*Missing` where the grammar's type admits `missing` or `error`.
- **Speed.** When every value has a Go type of its own and actions read the fields of struct values that have no
  plain form (a node, a named node type, a join, an `any` or a record) only to copy them, the generated parser builds
  the values directly, without the nodes `Parse` makes: on the benchmarks `ParseValue` then takes <!-- fig:typed-vs-parse-time -->0.68–0.97×<!-- /fig --> the time of `Parse` and <!-- fig:typed-vs-parse-memory -->0.21–0.35×<!-- /fig -->
  the memory (JSON <!-- fig:json-typed-time -->4.5 → 3.0 ms<!-- /fig --> and <!-- fig:json-typed-memory -->9.2 → 2.6 MB<!-- /fig -->; XML, CSV, the left-recursive calculator and the
  outline grammar alike; the Operators Rule calculator is about as fast). Otherwise
  `ParseValue` runs `Parse` and converts the tree, which takes <!-- fig:converted-vs-parse-time -->0.90–0.91×<!-- /fig --> the time of `Parse` and <!-- fig:converted-vs-parse-memory -->0.28–0.31×<!-- /fig --> the
  memory (minilang and the recovery grammar). The figures are those of the
  pinned [benchmark results](../benchmarks.md). The
  [design record](../design/records/012-typed-values.md) explains both. The types, their conversions and the typed rules add about
  as much code to `parser.go` as the parser itself.

  An action copies such a field when it writes `x.F`, where every value of `x` has one struct type, in a place that
  holds a value of the declared type of `F`: the value of a field of that type in a struct constructor and, in such
  a place of a list type, an argument of `concat` or, for an element, an argument of `list` or the result of the
  function of `map`. So `RuleDef{Name: $d.Name, Comments: concat($d.Comments, $more)}` copies, while any other read,
  such as `text($d.Name)`, `len($d.Comments)`, a cast, a comparison or a copy into a field of another type, makes
  `ParseValue` convert the tree.
- **Scratch reuse.** The typed runtime clears discarded undo entries after rollback, rule return and captured
  repetition elements. Parser recycling also clears saved-capture backing slices, so overwritten values do not remain
  reachable through pooled scratch after a later failed parse. Returned values remain valid. Output strings may still retain their own backing storage.
- **Named rules.** `ParseRuleValue("expr", input)` returns the selected rule's typed value as `any`.
  Its generated documentation lists each rule's Go result type; use a type assertion or type switch.
  It consumes the whole input and applies options once before looking up the name. Unknown names and
  invalid options return plain nil with an error. Ordinary parse failure returns the selected type's
  zero value: nil pointers and slices retain their dynamic type in `any`, while a nil interface stays
  nil. A successful rule whose value is nil also returns the selected type's zero value, with no error.
  This includes plain nil for `any` and join-interface results; `ParseValue` converts a tree, so its
  `any` result can hold a typed nil pointer.
  Recovery and conversion follow `ParseValue`, including `Error` values in joins and nil where
  a struct is expected. Direct typed execution uses the same full grammar guard as
  `ParseValue`; unsupported result or struct-field types and actions that read fields without a plain form other than
  to copy them use Node conversion.
  A rule whose value is an int, string or bool returns that Go type.
  `ParseRule` continues to return `Node`, and `ParseValue` continues to use the configured start rule.

## Related Topics

- [The Generated Go API](generated-go-api.md): `Parse`, `ParseRule` and the types of the untyped entry points.
- [Generating Parsers](code-generation.md): the `-types` option and the others.
- [Reading Trees](reading-trees.md): the `Node` access that typed values replace.
- [Types](types.md): the grammar types that these Go types come from.
