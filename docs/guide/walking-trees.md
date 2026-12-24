# Walking Trees

`value.Walk` visits a node graph without a hand-written recursion. `value.Cursor` applies point or range filters to node
spans, in the same order. This program parses a short sequence, visits its nodes, selects the nodes that overlap an
input range and writes the tree as JSON:

<!-- example: program main.go -->
```go
// main.go
package main

import (
	"fmt"
	"log"
	"os"

	"syntaxir.dev/sxir/pkg/compiler"
	"syntaxir.dev/sxir/pkg/grammar"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

func main() {
	parser, err := compiler.Compile(grammar.FromString("grammar.sxir", `@start
rule start = "a" "b"`), compiler.WithStart("start"))
	if err != nil {
		log.Fatal(err)
	}

	root, err := parser.Parse("ab", runtime.WithUnit(input.CodePoints))
	if err != nil {
		log.Fatal(err)
	}

	err = value.Walk(root, func(v value.WalkVisit) (value.WalkAction, error) {
		if v.Node.IsValid() {
			fmt.Printf("%s [%d,%d) depth=%d\n", v.Node.Kind(), v.Node.Start(), v.Node.End(), v.Depth)
		}
		return value.WalkContinue, nil
	})
	if err != nil {
		log.Fatal(err)
	}

	cursor := value.Cursor{Root: root, Unit: input.CodePoints}
	err = cursor.Range(0, 1, func(v value.WalkVisit) (value.WalkAction, error) {
		fmt.Printf("overlap: %s [%d,%d)\n", v.Node.Kind(), v.Node.Start(), v.Node.End())
		return value.WalkContinue, nil
	})
	if err != nil {
		log.Fatal(err)
	}

	if err := root.WriteJSON(os.Stdout); err != nil {
		log.Fatal(err)
	}
	fmt.Println()
}
```

```text
tuple [0,2) depth=0
string [0,1) depth=1
string [1,2) depth=1
overlap: tuple [0,2)
overlap: string [0,1)
{"start":0,"end":2,"value":[{"start":0,"end":1,"value":"a"},{"start":1,"end":2,"value":"b"}]}
```

The visit gives you the value reached by the current edge as a `Node` (the zero `Node` for nil, and a `KindValue` node
for a scalar in a field or in a nested `[]any`), its parent, its depth and the incoming edge. Return `value.WalkSkip` to omit the descendants of a visit, `value.WalkStop` to end the walk
successfully, or an error to stop with that error. A node's elements are visited before its fields; with source
information, a capture that labels an element is visited only as that element, so a walk stays linear in the size of
the tree however deeply operators nest. A shared node is visited once for each incoming edge, and a cycle
on the active path returns a `*value.CycleError`, which `errors.As` can inspect. The order of the visits, the cursor
methods `At` and `Range`, and the rule that the unit of the cursor must be the unit of the parse are defined in
[Traversal](../../spec/runtime/nodes.md#traversal). Generated Go parsers expose the same walker as `Walk`.

Use `Node.WriteJSON` instead of `json.Marshal` for very deep results: it writes the graph without recursion, whereas
`encoding/json` gives up beyond its own nesting limit.

## Related Topics

- [Reading Trees](reading-trees.md): values, positions, printing and JSON.
- [Output Schemas and Structural Queries](output-schemas-and-queries.md): finding nodes by their shape.
- [Incremental Parsing](incremental.md): snapshots keep a stable tree while a document changes.
