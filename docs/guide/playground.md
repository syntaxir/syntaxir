# The Playground

The [SyntaxIR playground](https://syntaxir.dev/playground/) lets you write a grammar, type an input and inspect the tree as you edit. Everything runs in your browser: SyntaxIR is compiled to WebAssembly, so grammar text and input are not sent to a server.

This guide covers the playground's controls, shared links, limits and WebAssembly API.

- [Using the playground](#using-the-playground)
- [Export and compare](#export-and-compare)
- [Limits and cancellation](#limits-and-cancellation)
- [Nesting limits](#nesting-limits)
- [Shared links](#shared-links)
- [The WebAssembly API](#the-webassembly-api)

## Using the Playground

The page has a grammar editor and an input editor side by side (stacked on a phone), a status line, an error list and
a result panel. Every edit re-parses after a short pause; the grammar is compiled again only when it changes.

| Part | What it does |
|:--|:--|
| **Example** | Loads one of the grammars of [`examples/`](../../examples/README.md) or [`parsers/`](https://github.com/syntaxir/alpha-parsers/blob/main/README.md) with a sample input: the calculator (Operators Rule and left-recursive), JSON, CSV, XML (and an XML error), the indentation outline, and minilang (and a minilang input that `#recover` recovers from) |
| **Start** | The start rule (`sxir parse -s`), one of the rules marked `@start`. The default is the grammar's default start rule. A selected rule that is not a start rule, as in a shared link or after an edit of the grammar, stays selected and is reported as an error |
| **Options** | The position unit (code points or bytes, `-unit`), the backend (`-backend`; the playground's default is bytecode, where `sxir` uses closure) and recognition mode (`Recognize`, which builds no tree), **Default value** (`-default-value`: drops value actions and declared rule types, so the tree is the default node tree; predicates still run), and **Source info** (`-source-info`: the rule of each node and the names of its captures, which `sxir parse` leaves out by default), **Incremental** (keeps a `Document` and reparses it after each edit of the input, and the status shows how much it reused) and **Limits** (compute, memory, input length and nesting depth; an empty field keeps the default). Like `sxir parse -recognize`, recognition reports the same syntax errors as a full parse; where the command prints `ok` only for an input without errors, the playground also shows an input that `#recover` recovered from as a match, with its errors |
| **WASM compiler** | Go is the default. Sites built in dual mode also offer TinyGo. The selection stays in the shared URL's `compiler` query parameter; a TinyGo link on a Go-only site shows an unavailable message |
| **Format** | Formats the grammar like `sxir fmt`, keeping comments. The change can be undone |
| **Share** | Copies a link that holds the grammar, the input and the options (see [shared links](#shared-links)) |
| **Cancel** | Shown while a parse runs: it stops the parse (see [limits and cancellation](#limits-and-cancellation)) |
| Status line | Whether the input matched (with or without a value, or after recovering from errors), the number of nodes, the start rule and the parse time |
| Errors | Grammar errors with their positions, the syntax error that stopped the parse, or the errors `#recover` recovered from. Click one to jump to it. The editors also mark the position and the line number |

The result panel has nine tabs:

| Tab | Contents |
|:--|:--|
| **Tree** | The tree as a collapsible outline: a string node's text, a tuple or list node with its number of elements, an error value with its message, a struct with its type, fields and span, the span `start–end` of each node in the chosen unit, and, with **Source info**, the rule (`@rule`) of each node and the capture names that label its elements. Hovering a node highlights its span in the input, clicking selects it, and double-clicking (or Enter) selects the text in the input editor. Moving the caret in the input reveals the deepest node under it |
| **JSON** | The tree exactly as `sxir parse` prints it |
| **S-expression** | The tree as `sxir parse -f sexpr` prints it, highlighted: struct and named node types, field and capture labels, rule suffixes, strings, numbers and keywords such as `nil` and `error` |
| **Rules & types** | The rules with their declared types, and the types of the grammar. Click a name to jump to its definition, or "parse from here" to make the rule the start rule |
| **Trace** | The rule calls of the parse in order, as `sxir trace` prints them for the selected backend (`-backend`; the backends can make different calls), optionally only those of some rules and only to some depth |
| **Profile** | The calls, memo hits and costs of the rules on the selected backend, with hints, as `sxir profile` reports them |
| **Stream** | Parses with `ParseStream`, giving the input in chunks of the chosen size, and lists each element of the `#stream` repetition with the amount of input read when it was delivered |
| **Generated parser** | Go or TypeScript source for the grammar, with the available generation options |
| **Compare backends** | The results from the closure, bytecode and bytecode-iterative Go engine backends for the same grammar and input |

The Tree tab shows at most 100 direct children per page. **Previous children** and **Next children** replace that
page and show its range and total. Initial automatic expansion creates at most 400 rows, including page controls.
**Expand shown** expands the displayed pages up to a 5,000-row cap; use the page controls to browse other siblings.
At the cap, expanding another branch compacts the display around its path. Caret moves reveal deferred children
without displaying all preceding siblings. If an ancestor path itself cannot fit, a subtree view provides a
**Show complete tree** button. The parsed tree and its JSON/S-expression remain complete.

In the editors, Tab inserts indentation; press Escape first to move the focus with Tab instead. Inputs larger than
200,000 characters are shown without highlighting to keep typing responsive.

Parsing runs in a Web Worker, so a slow parse never freezes the page. A parse that takes more than 10 seconds is
stopped and the worker is restarted; edits made in the meantime are parsed on the new worker.

## Export and Compare

The **Generated parser** tab exports Go or TypeScript source. Go accepts a package name; both languages support
`-types` and `-recognize`. Long source files are paged for display. A Go parser is two files, `parser.go` and
`api.go`, which the tab shows one after another, each under a banner (`// ===== parser.go =====`). **Copy** copies the
complete displayed text, which is not one compilable file. **Download parser.go** and **Download api.go** save the two
files separately, to be put in one directory (a Go package named by the package field); they import
`syntaxir.dev/sxir/pkg/runtime/libgo`, so the module needs `go get syntaxir.dev/sxir`. A TypeScript parser is `parser.ts`, `lib.ts` and, with `-types`, `types.ts`, offered the same way (saved
separately, into one directory). Shared links retain the selected language and generator options.

The **Compare backends** tab runs the same grammar, input, start rule, recognition mode and position unit with the
closure, bytecode and bytecode-iterative Go engine backends. It compares match and recovery status, values, errors
and positions. Generated Go and TypeScript parsers are exported from the **Generated parser** tab; the comparison
does not execute them. Long reports are paged for display, while **Copy** copies the complete report. Error line and
column values are one-based;
columns and offsets use the selected position unit. The report shows at most 100 differences and summarizes the total.
An equal result means that these three engine backends agreed for this input and option set. The summary shows the
result in the status colours: agreement in green, differences in amber and a failed comparison in red. It also gives
the median time of each backend over five parses of the same input.

## Limits and Cancellation

The **Limits** fields set `runtime.Limits` for the parse ([Cancellation and Limits](cancellation-and-limits.md)). An empty
field keeps the engine's default, except the nesting depth, which the playground lowers (below). A parse that exceeds a
limit fails with the engine's error.

**Cancel** stops the running parse, including one of a trace, profile, stream, Document or backend comparison,
through its context. WebAssembly runs on one thread, so a parse hands control back to
the worker every 50 milliseconds, and the worker then reads the cancellation. The parser keeps running, so the next
parse does not have to load it again. A parse that has finished is not cancelled: the tree of a very large result is
still encoded and shown, and the 10-second limit on a call covers that time.

### Nesting Limits

In the browser, the Go code runs on the JavaScript engine's stack, which is far smaller than the stack of a native Go
program. The playground therefore limits nesting more than the engine does:

- With the bytecode backend (the default) and the closure backend, recursive rule calls may nest at most **350** deep,
  instead of 100,000 (`runtime.Limits.Depth`). Deeper input ends with the engine's error
  `nesting too deep: more than 350 nested recursive rule calls`. A JSON array nests three recursive rule calls per level,
  so this allows about 115 nested arrays, where `sxir parse` handles thousands. The bytecode-iterative backend keeps rule
  calls on its own stack and has no such limit.
- Trees nested more than **350** levels deep are not shown: the input matches, and the status says how deep the tree
  is. The indented JSON and the tree view grow with the depth.

In measurements with the example grammars, WebKit (Safari's engine), which has the smallest stack of the three engines
measured, held 3.9 times the rule limit with the bytecode backend and 2.1 times with the closure backend for nested
input. The margin is lowest for long chains of prefix or right-associative operators in the left-recursive calculator,
whose operator rules nest once per operator: in WebKit it is about 1.9 with bytecode and 1.4 with closure (see
[design record 016](../design/records/016-web-site-and-playground.md#nesting-and-the-browsers-stack)). With the closure
backend, a rule call takes more stack the more deeply the rule's expressions nest, so a rule with a few nested
expressions can overflow below the limit. If a parse overflows the stack, the worker is restarted and the status says
so.

These limits are on the parse of the input. The grammar text has no nesting limit: a grammar with a few hundred nested
groups can overflow the stack while it is compiled or formatted, and one with a chain of a few thousand rules while it
parses.

### Shared Links

The state of the playground is kept in the URL fragment, so reloading the page keeps your work and a link reproduces it.
The fragment is `#z=` followed by the state as JSON, compressed with deflate (`CompressionStream`) and encoded as
base64url; browsers without `CompressionStream` write `#j=` with the JSON uncompressed. The fragment is never sent to
the server. `#example=<name>` opens an example by name, for example `playground/#example=minilang-recover`.
Following another shared link in the same page restores every option, including the start rule and result tab,
even when grammar and input are unchanged. Changes to parsing options trigger a new parse; tab-only navigation
preserves the editors and shows the existing result without reparsing (the Go tab generates code).
If editing, sharing or navigation overlaps compression or link loading, the most recent action wins. Older work
cannot replace its state or URL. Share copies its own completed link; a request superseded by a later action does
not copy. The landing page's live-example link likewise follows the newest input. If encoding or decoding fails,
the existing state/link is retained and the browser console reports the failure.

Code blocks of grammars in this documentation have a **Playground** button that opens them in the playground.

## The WebAssembly API

`sxir.wasm` (built from `cmd/playground/` with `GOOS=js GOARCH=wasm`) installs a global object `sxir` when it starts. Each
method takes a request encoded as JSON, so it can be called from a worker, a page or Node. `parse`, `trace`, `profile`,
`stream`, `documentOpen` and `documentEdit` return a promise of the response encoded as JSON, so that `cancel` can be
called while they run; the other methods return the response. One parse runs at a time: a call during another returns
`{error}`.

| Method | Request | Response |
|:--|:--|:--|
| `compile` | `{grammar}` | `{ok, package, rules: [{name, type, line, col}], types: [{name, kind, spec, line, col}], start, diagnostics: [{line, col, message}]}` |
| `parse` | `{grammar, input, start, unit, backend, recognize, sourceInfo, defaultValue, limits: {compute, memory, input, depth}, runs}` | `{compile, start, matched, json, sexpr, nodes, depth, errors: [{pos, line, col, expected, messages, message}], recovered, error, limit: {kind, limit, used, requested, hotspot}, cancelled, micros, runs}` |
| `trace` | the `parse` request and `{rules, showDepth, maxEvents}` | the `parse` response and `{text, events, truncated}`: `text` is what `sxir trace` prints with the request's backend (bytecode when it names none) for the first `events` events |
| `profile` | the `parse` request | the `parse` response and `{text, profile}`: `text` is what `sxir profile -n 0` prints with the same backend |
| `stream` | the `parse` request and `{chunkSize}` | the `parse` response and `{elements: [{json, sexpr, read}], count}` |
| `documentOpen` | the `parse` request | the `parse` response and `{stats: {evaluated, reused, memoHits, resumedElements}}` |
| `documentEdit` | `{start, end, text}`: replaces that range of the input, in the Document's unit | as `documentOpen` |
| `documentClose` | `{}` | `{}` |
| `cancel` | none | none |
| `format` | `{grammar}` | `{formatted, diagnostics}` |
| `generate` | `{grammar, language, package, start, types, recognize}` | `{code, diagnostics}` |
| `version` | | `{api, go, module, revision, modified}`: `api` is the version of this API |

`matched` is true when the parse succeeded, including a start rule that matches without producing a value (then
`json` is empty) and a parse that recovered from errors (then `recovered` is true and `errors` lists them); a syntax
error that stops the parse, a limit, a cancellation or another error such as a runtime error in an action, makes it false. `json` and `sexpr` are exactly what `sxir parse` prints with `-f json` and `-f sexpr` (with `-source-info` when `sourceInfo` is true, without the final newline), and
`message` is the description of an error as the command prints it after `line:col:`. A field of `limits` that is 0 or absent keeps the default, and `depth` overrides the [nesting limit](#nesting-limits) (for any backend). `nodes` and `depth` are the number of
nodes of the tree and how deeply they nest. `runs` (default 1, at most 100) parses the input that many times; `micros`
is then the median time of those parses and `runs` is the number of parses it is measured over. An empty `start` selects the grammar's default start rule; a `start` that is not a start rule is reported as the
error `rule X is not a start rule; parsing can begin only at a rule marked @start`, or `rule X is not defined` if
the grammar does not define it (in `error` for `parse`, in `diagnostics` for `generate`). `unit` is `codepoints` (the
default) or `bytes`; `backend` is `closure`, `bytecode`, `bytecode-iterative` or empty, which selects bytecode. Grammar diagnostics
count columns in code points. A request that cannot be decoded, which includes one with a field that the method does
not have, or an internal error, returns `{error}`.

In Node:

```js
require("./wasm_exec.js"); // from $(go env GOROOT)/lib/wasm
const go = new Go();
const { instance } = await WebAssembly.instantiate(fs.readFileSync("sxir.wasm"), go.importObject);
go.run(instance);
const res = JSON.parse(await sxir.parse(JSON.stringify({ grammar: '@start\nrule main =  "a"+ ', input: "aaa" })));
```

The binary is about 35 MB before compression (7.9 MB with gzip or 5.4 MB with Brotli). The landing page loads it only when its live example scrolls into view.
