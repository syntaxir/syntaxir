# Contributing

Bug reports, ideas and pull requests are welcome. SyntaxIR is pre-release and has one maintainer, so they are handled on
a best-effort basis and no response time is promised.

## What May Change

The language, the Go API and the file formats may change before the first tagged release. Go modules give a v0 version
no compatibility guarantee; [Releasing](docs/releasing.md#version-numbers) states which surfaces are meant to stay stable
once releases exist, and how a change to one of them is announced.

## Reporting a Problem

- A vulnerability is reported privately, as [SECURITY.md](SECURITY.md) describes. Do not open a public issue for it.
- Everything else is an [issue](https://github.com/syntaxir/syntaxir/issues). For a bug, give the grammar, the input,
  the backend or generator flags, the SyntaxIR commit, what happened and what you expected.

## Making a Change

Open an issue before a change that adds a feature, changes the language or a public API, or is large, so that the design
is agreed before the code is written. A change of the language or of the runtime behavior updates its
[specification](spec/README.md) and guides together with the code.

[Development](docs/development.md) states how the repository is built, which checks a change needs and what every test
must do. In short:

```bash
go test ./...               # the root module
cd site && go test ./...    # the documentation site
```

Generated files come only from their generators. [Commit Messages](docs/commit-messages.md) describes the form of a
commit.

Contributions are accepted under the project's [license](LICENCE), Apache-2.0, as its section 5 provides.
