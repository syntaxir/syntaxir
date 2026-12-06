# Benchmarks

SyntaxIR's timed benchmark results are published as the
[performance board](https://syntaxir.dev/board/), with its
[hostile-inputs page](https://syntaxir.dev/board/hostile/): throughput against the Go standard
library, scaling, hostile inputs, latency and sizes. The board is the single source of the results.
[performance.md](performance.md) describes how the benchmarks are measured and analyses them.

## Board Versions

The repository [syntaxir/bench](https://github.com/syntaxir/bench) holds the harness. It runs the
benchmarks of a SyntaxIR checkout by the [timed measurement method](performance.md#timed-measurement-method)
and publishes each valid capture as a board version. A board version is one signed commit of the
repository's [`board` branch](https://github.com/syntaxir/bench/tree/board) and holds:

- `board.json`, the data that the board draws;
- `figures.json`, the figures that the documents quote, generated from `board.json`;
- the raw result files;
- `manifest.json`, which gives the SHA-256 digest and size of every other file.

[`site/benchmarks.json`](../site/benchmarks.json) pins the board version that this version of
SyntaxIR quotes. It names the repository, the full commit and the SHA-256 digest of the commit's
manifest. The board's [run section](https://syntaxir.dev/board/#run) names the pinned commit, links
to its raw result files and gives the command that reruns the capture. The site's build downloads
the files that the manifest lists and checks each one against the manifest
([the board pin](site.md#the-board-pin)).

## Figures

A number that a document takes from the results is quoted, not typed in. It is marked as a figure
of [`site/figures.json`](../site/figures.json), the pinned commit's `figures.json`
([documentation style](documentation-style.md)). `go run ./cmd/timed pin` of syntaxir/bench moves
the pin and rewrites the quotes in one change. A test of the site fails when a quote differs from
its figure, and the site's build fails when `site/figures.json` is not the pinned commit's file.
