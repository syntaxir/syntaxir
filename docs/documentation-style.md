# Documentation Style

How the SyntaxIR documentation is organized and written. It applies to the tutorial, the guides, the cookbook and the
specification; design pages, design records and optimization records follow their own rules. Pages that break a rule that a test
checks fail `cd site && go test ./...`; the rest is checked in review.

## Kinds of Pages

Every page has one job, and a reader should be able to tell which from the directory.

| Kind | Directory | Job | Template |
|:--|:--|:--|:--|
| Tutorial | `docs/tutorial/` | Teaches the language and the tools in order, one lesson at a time | [TEMPLATE.md](tutorial/TEMPLATE.md) |
| Guide | `docs/guide/` | Explains one feature in depth, for a reader who has a use for it | [TEMPLATE.md](guide/TEMPLATE.md) |
| Cookbook | `docs/cookbook/` | Solves one concrete task with complete, runnable files | [TEMPLATE.md](cookbook/TEMPLATE.md) |
| Specification | `spec/` | Defines the behavior that implementations must have | [TEMPLATE.md](../spec/TEMPLATE.md) |
| Design overview | `docs/design/` | Explains the stable base design: stages, representations, invariants and the reasons for them. It holds what the code does not show or shows only with difficulty, and leaves field lists, file inventories and per-function detail to the code and its package comments; a fact that changes often does not belong. A precise list is replaced by a pointer to the package | None; a page opens with what it explains |
| Design record | `docs/design/records/` | Records a decision, its alternatives and its validation | [000-template.md](design/records/000-template.md) |
| Optimization record | `docs/optimizations/logs/` | Records a measured mechanism | [000-template.md](optimizations/logs/000-template.md) |

A page that does two jobs is two pages. A guide that grows a section a reader would look for on its own, or that
mixes several independent options of a command, is split; a recipe that explains a feature points to the guide instead.

### Links

Links point from the page that depends on another to the page that it depends on, so the specification can be read
alone, a guide can be read with the specification, and so on. `TestDocumentLinkDirections` enforces this.

| A page of this kind | May link to |
|:--|:--|
| Specification | The specification, and standards (`rfc-editor.org`) |
| Guide | The specification, guides, design and optimization records, `docs/performance.md` and `docs/benchmarks.md` |
| Cookbook | The specification, guides and other recipes |
| Tutorial | Anything but code |

Guides and recipes do not link to project documents (the other files of `docs/` and the Markdown files of the
repository root) or to the tutorial. No guide links to the cookbook, and no recipe links to design records or
performance documents. A link to a section names its heading, so a renamed heading breaks the link, and the site check
reports it. Keep headings stable, and when a page is split or renamed, update the links in the same commit.

### Code References

The specification is the source, and the code depends on it: the specification defines the language, the
runtime contract and the public API, the code implements them, and conformance tests pin the code to the
sections they name. A page that refers to code depends on the code instead, and code changes, so every such
reference is a cost of keeping it in sync. `TestDocumentCodeReferences` enforces the following.

| A page of this kind | May refer to code |
|:--|:--|
| Specification, including the proofs | Never. A public API element appears only as the specification defines it; that is a definition, not a reference |
| Guide, cookbook, tutorial, README | Never, and no links to code. Public API names cite the specification that defines them |
| Design pages and records, optimization records, performance documents | Only at the level of packages, such as "the cost view lives in the compiler package". No functions, types, fields, files or lines. Optimization records may link to commits, which never change |

The one exception is `docs/design/proof-evidence.md`, which lists the test functions that check the proofs: it may name
them, and `TestProofEvidenceNames` fails the docs and code gates for a name that no test file declares, and for a
name that several packages declare unless the page writes the package before it. Every other design page keeps to the
rule above.

No page cites a line number: lines move with every edit. A reference to code in a reader-facing page is any link to a
file or directory of the repository's code (the programs of `examples/` are written for readers and are not code in this
sense), any name of a Go file of the repository, any path under `internal/`, a line of a source file and any identifier
that matches an unexported Go declaration or an exported name that an internal package qualifies. The names of files
that a reader creates or that `sxir gen` writes (`main.go`, `parser.go`, `types/types.go`), the line numbers of
error-message examples, public API names and the names of Exec IR operations (`action.dropKids`), which the
specification defines, are not references. The protocol names of the language server are not references either: the JSON
keys of its structs, the method names it dispatches (`textDocument/codeAction`), their segments, and a dotted chain made
only of them (`textDocument.codeAction.dataSupport`). Nine of them also declare Go identifiers (`codeAction`,
`documentChanges`, `documentHighlight`, `documentSymbol`, `lintDiagnostics`, `newText`, `prepareRename`,
`publishDiagnostics`, `semanticTokens`); they are accepted as protocol names, because every span they suppress names the
protocol. A chain with any part that is not a protocol name stays a reference.

The test also checks the internal documents: a link to a file of the code, a Go file name, a path below a package, a
line number and an unexported identifier are violations there too. Violations that existed when the rule was adopted
are listed in `site/testdata/coderefs_allowlist.tsv`, with the number of references per file, category and
token. The list only shrinks: a reference that is not listed fails the test, and so does an entry whose references have
gone, until the entry is removed or lowered. Rewrite the page, then lower the entry.

### Indexes

Each directory with an index (`README.md`) lists every page of the directory in the order of `site/config.json`,
grouped the same way. Add a page to both in the same commit. The label of an index entry is the page title, or
the title without a trailing qualifier.

## Titles and Headings

- Use Title Case for every heading of every level: capitalize the first and the last word and every other word,
  except articles (a, an, the), coordinating conjunctions (and, but, or, nor, for, so, yet) and prepositions of up to
  three letters (as, at, by, in, of, off, on, per, to, via, vs). Prepositions of four letters or more are capitalized
  (With, From, Into, Over, Through), and so is the adverb in "Up to Date". `TestHeadingTitleCase` enforces this for the
  tutorial, the guides, the cookbook, the specification, the project documents of `docs/` and the README.
- Words in code spans stay as written (`sxir gen`, `foldl`). Every part of a hyphenated word is capitalized
  (Built-In, Indentation-Based).
- The title of a page names what the page is for. Tutorial titles name what the reader builds or learns, guide
  titles name the feature (a noun phrase), recipe titles start with a verb for the task, and specification titles name
  the construct.
- The page title and the label of its entry in the index agree.
- Do not number headings in guides, the cookbook or the specification. A number breaks every link to the sections
  after an insertion. A tutorial lesson that has steps names them in its text, not in its headings.
- A heading is a noun phrase or an imperative that the reader can find again; a question is allowed in a
  troubleshooting list only.

## Voice and Terms

- **Tutorial.** Second person, imperative, present tense: "Create `calc.sxir`." "Run it." No "we" and no "let us".
- **Guide.** Second person for procedures. Declarative present tense for behavior. Do not hedge behavior that the
  specification defines; state it once and link to the specification. Keep advice (what to prefer) apart from the
  contract (what happens) in separate sentences or paragraphs.
- **Cookbook.** The problem in a sentence or two, then the solution. Steps are imperative.
- **Specification.** Third person, declarative present tense. MUST, SHOULD and MAY only as the
  [specification README](../spec/README.md) declares them. No second person, no advice, no performance remarks, no
  history of the feature.
- One name for one concept, taken from the [glossary](../spec/glossary.md): Rule Expression, Rule Declaration Statement,
  Operators Rule, Value Action, Predicate Action, start rule, position unit, code point, node. Defined terms are
  capitalized as the specification capitalizes them. A new term lands in the glossary before it is used in a page.
  "Operators Rule" is the only name of that construct.
- American English. Write "Go API", "TypeScript", "WebAssembly" and "`.sxirc`". Say "input" for the text that a
  parser reads and "grammar source" for a `.sxir` file.
- Write for the reader of the published page. Do not mention chats, requests, review, the order in which work was
  done, issue numbers or agents. A page does not describe how it differs from an earlier version; a migration is
  a section that tells the reader what to change, with the old and the new spelling.

## How a Page Opens and Ends

- A page opens with one to three sentences saying what it is and who needs it. It does not start with "This document"
  or "This guide". A guide shows basic usage before options.
- A section opens with its point, then shows the example, then states the rule that the example demonstrates. A long
  page lists its sections near the top only when a reader would use the list to jump.
- A guide ends with Related Topics, a tutorial lesson with Next Steps. A cookbook recipe follows its template: a
  "**Problem.**" paragraph, the solution with its files, Expected Output, How It Works, and Variations and Limits.
  `TestCookbookRecipes` enforces the paragraph and the order of the sections.
- The first line of a code block that holds a file the reader should save is a comment with the file name
  (`// main.go`, `// rules.sxir`). The extraction rule of the cookbook relies on it.

## Examples

Every example is run, and its output is pasted from that run. An example that a reader copies must work as printed.

- Tag every fence. Grammars are `sxir`, Go is `go`, TypeScript is `ts`, JSON is `json`, shell commands are `bash`
  (not `sh` or `console`), and the output of a program or a command is `text`, as is a synopsis of a command's flags, which is not run.
  An untagged fence is a mistake.
  `TestCodeFenceLanguages` enforces this.
- Draw a diagram as a `mermaid` fence when it has more than a handful of nodes, branches or labeled edges; the site
  renders it in the reader's color theme and keeps the fence text where scripts do not run. Keep a small sketch
  (a short pipeline or a tree of a few lines) as a `text` fence, which reads the same everywhere. A diagram shows
  structure; a label is a word or two, and the prose carries the explanation. Only pages that contain a `mermaid`
  fence load the renderer.

  ```mermaid
  flowchart LR
    A[Grammar text] --> B[Syntax tree]
    B --> C{Valid?}
    C -- yes --> D[Program]
    C -- no --> E[Diagnostics]
  ```

- Write a formula as TeX between dollar signs, as in $x_i$ in a sentence; that is inline math. A paragraph that begins
  and ends with `$$`, with each delimiter alone on its line, is display math, and so is a `math` fence. Write `\$` for
  a dollar sign in prose. Only pages that contain a formula load the renderer, which ZeroSite publishes with the site.

  $$
  \sum_{i=1}^{n} i = \frac{n(n+1)}{2}
  $$

- Put a command and its output in separate blocks, the command first, with no `$` prompt, so a reader can copy the
  command. `TestNoCommandPrompts` enforces this.
- Name the file a grammar is saved under in the first line of its block: `// pairs.sxir`. A block whose first line is
  `// pairs.sxir (changed rules)` replaces the rules of that name in the file that the page saved before. A block with
  `@start` is a complete grammar. `TestDocumentationExamples` compiles every complete grammar and runs every command
  block (lines that start with `sxir`) against the output that follows it, in a directory per page, with the files of the
  page saved in the order of the page. It takes about 25 seconds. A file that is not a grammar is saved from a `cat NAME`
  block with the text block after it, or from a `cat > NAME <<'EOF'` block. In a shown output, a line of only `...`
  stands for any number of lines. A command may show its standard output alone.
- The test also builds and runs the Go and TypeScript programs that call generated parsers. Name a program file in the
  first line of its block, `// main.go` or `// main.ts`, and run it from a command block of `go mod init`, `go get`,
  `go generate`, `go run`, `go build`, `go test`, `go vet`, `go tool`, `node` or `sh script.sh` lines, with its output after it (a
  text block, or a json or html block for JSON or HTML). Program and `sxir` commands with no shown output must succeed. Every `bash` block that runs `sxir` is run by a test or
  marked with the reason why it is not (`TestEverySxirCommandRuns`): a command block holds only `sxir` commands, comments, variable assignments and `awk`
  lines that write an input; `<!-- example: unchecked -->` runs one whose output differs between runs without comparing
  it, and `<!-- example: alpha-parsers commands -->` one that takes a grammar from the alpha-parsers module. Show the steps that a reader takes, from `go mod init` on; a `cat` line in
  such a block shows a file that the commands wrote. Run TypeScript with `node main.ts` (Node.js 22.18 or later strips
  the types; mention other runtimes such as tsx, Deno or Bun in a sentence). The module of the page requires SyntaxIR from the checkout, offline. A short program with no command
  block of its own is marked `<!-- example: program NAME [module PATH] -->`: it runs with `go run NAME` (a Go
  fragment without a package clause becomes the body of `main`, in a module PATH, `example.com/app` by default) or
  `node NAME`, and its output is the text block after it or, without one, the trailing `// ` comments of its lines,
  where `...` inside a line stands for any text, as it does in every shown output: write times and memory sizes as
  `...` and give the measured values in the prose. Output whose measurements are the point of the page keeps
  its values, and its program is marked `measured`, which compares the rest; `unchecked` compares nothing, for a
  program whose output the page does not show; `args WORDS` gives a program its arguments, and `alone` runs it in a
  module of its own, with copies of the page's other files, when the page's commands set up a module afterwards. A page whose programs run from the root of the repository is
  marked `<!-- example: repository -->`: they run in a module that stands in for it, with the paths of the
  repository that the commands name. A page that needs a file of the repository beside its own says
  `<!-- example: copy PATH -->`.
- Every Go block with a package clause is a program that a test runs, through a program marker or a later `go run`,
  `go build` or `go test` command of the page. `TestEveryGoProgramRuns` fails for any other, unless `unrunPrograms`
  lists it with the reason. A program that uses the ready-made parsers is marked
  `<!-- example: alpha-parsers program NAME -->`; `TestReadyMadeParserExamples` runs it, and is skipped unless
  `$SXIR_ALPHA_PARSERS` names a checkout (`hack/test-alpha-parsers.sh` sets it).
- Mark what the test cannot know with an HTML comment on the line before the fence, which readers do not see:
  `<!-- example: error -->` for a grammar that is rejected on purpose (it must not compile),
  `<!-- example: file NAME -->` for any block that is a file to save (a JSON input, a text input),
  `<!-- example: skip: reason -->` for a block that is not run, with the reason (a time of this machine, an output of a
  fragment), and `<!-- example: use docs/tutorial/other.md -->` anywhere on the page for the files that another page
  saves. Prefer a real example to a skip.
- Write a complete `package main` program when the program is the point, and statement fragments otherwise, never half a
  function. Handle errors: `log.Fatal(err)` in programs, `return err` in fragments. Do not use `panic` and do not
  ignore errors.
- Grammars are formatted with `sxir fmt`. A rule body that spans lines is parenthesized, because a line break
  before the action ends the rule. Types come first, then rules in the order a reader needs them. `main` is the start
  rule unless the page is about start rules.
- State the unit of every position that is shown, or write it as `line:column`. Write ranges as `[start, end)`.
- Machine-dependent numbers (times, sizes of memory) say on what they were measured, and a page says that they differ
  between machines.
- A number that a guide takes from the benchmark results (a range of ratios, a time) is not typed in. Mark it
  `<!-- fig:NAME -->0.44–0.61×<!-- /fig -->` with a figure `NAME` of [benchmarks.md](benchmarks.md#figures):
  `go run ./cmd/board pin` of [syntaxir/bench](https://github.com/syntaxir/bench) rewrites the marked text with the
  figures of the pinned results (`site/figures.json`), and a test of the site fails when it differs. A figure that the
  catalog lacks is added to `boardgen/figures.go` of syntaxir/bench. A number from a measurement that
  the page itself describes (the output of a program that the page shows) stays in the page.

## Before Committing a Page

1. Run the examples of the page, and compare the output that the page shows with the output that you get.
2. Run `cd site && go test -count=1 ./...` and `go test ./spec/...`. They check link directions, headings and the
   anchors of links. The build check of [website maintenance](site.md) checks the links of the rendered site.
3. Update the index of the directory, `site/config.json` and the pages that link to a page that you moved or split.
4. Regenerate generated pages (`spec/language/syntax.md`) instead of editing them.
5. Read the page once as the reader it is for, without the context of the change.
