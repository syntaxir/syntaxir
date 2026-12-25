# Shipping a Parser

A grammar becomes useful when other code can call it. There are three ways to ship one: compile the grammar in your
program at start-up, which is what the previous lessons did; generate Go source, so that the program needs neither the
engine nor the grammar; or save a compiled grammar and load it. This lesson shows the last two and the choice of a
backend.

## What You Will Build

A `config` Go package generated from the configuration grammar, and a compiled grammar file that the command line
accepts in place of the source.

## Before You Start

<!-- example: use docs/tutorial/typed-trees.md -->
Complete [Building Typed Trees](typed-trees.md): you need `config.sxir` and a Go module (`go mod init example.com/hello`).

## Generating a Standalone Go Parser

`sxir gen` turns a grammar into Go source, so your program does not need the SyntaxIR engine or the grammar at run time.
The generated package (`parser.go`, `api.go` and a copy of the parser library in `internal/libgo`) uses only the standard
library and SyntaxIR's small `pkg/runtime` packages, so your module still requires `syntaxir.dev/sxir`. `-module` is the import
path the package will have, so it starts with your module path. Generate it into a `config` package:

```bash
sxir gen -g config.sxir -module example.com/hello/config -o config
```

and call it:

<!-- example: program main.go module example.com/hello -->
```go
package main

import (
	"fmt"
	"log"

	"example.com/hello/config" // your module path
)

func main() {
	node, err := config.Parse("port = 8080\n")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(node)
}
```

```text
Config{Entries: [Entry{Key: Key("port"), Value: Number("8080")}]}
```

The generated `Node` type mirrors `value.Node`, and the generated parser gives the same trees and errors as the
engine. `config.ParseRule(name, input)` starts at another rule. The generated entry points accept functional
options: `config.Parse(input, config.WithUnit(config.Bytes), config.WithLimits(config.Limits{Depth: 600_000}))`.
`sxir gen -max-depth 600000` sets the generated default; omitted or zero keeps 100,000.

## Backends and Compiled Grammars

A grammar can run on several backends with identical results: the closure-compiled engine, which the command line runs a grammar source on by default, a bytecode VM, and
a bytecode VM that uses an explicit stack instead of the Go stack for deeply nested input. Choose one on the command line
or in Go:

```bash
printf 'port = 8080\n' | sxir parse -g config.sxir -f sexpr -backend bytecode
printf 'port = 8080\n' | sxir parse -g config.sxir -recognize -backend bytecode-iterative   # recognize only, prints ok
```

```go
n, err := p.Parse("abc=12") // also runtime.WithUnit(input.Bytes); p.Recognize("abc=12") checks only; p.(*vm.Parser).Iterative() selects the iterative VM
```

`sxir compile -g config.sxir -o config.sxirc` saves a compiled grammar that `sxir parse` accepts in place of the
`.sxir` file (`sxir parse -g config.sxirc ...`), and `vm.LoadParser` loads it without recompiling. The file serves
the parses of one mode: `-mode parse` (the default) for parsing, `-mode recognize` for `-recognize`, and `-mode document`
for documents and traces.
`sxir convert -to json config.sxir` converts a grammar to JSON, which is handy for tools that generate grammars.
The [Running Parsers](../guide/running-parsers.md) guide describes the backends and options in detail, and the
[Compiled Grammars](../guide/compiled-grammars.md) guide the `.sxirc` format.

## Next Steps

[Handling Big and Live Input](big-and-live-input.md) covers input that does not fit in memory and text that is edited
while parsed. The guides [Generating Parsers](../guide/code-generation.md), [Generated TypeScript
Parsers](../guide/typescript.md), [Compiled Grammars](../guide/compiled-grammars.md) and [Using the Ready-Made
Parsers](../guide/ready-made-parsers.md) go further, and the cookbook recipe [Ship a Parser and Keep It Up to
Date](../cookbook/ship-a-parser.md) shows how to keep generated code in step with the grammar.
