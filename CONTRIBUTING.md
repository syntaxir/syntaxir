# Contributing

SyntaxIR is pre-release and has one maintainer.

## What May Change

The language, the Go API and the file formats may change before the first tagged release.
[What a v0.x Release Promises](docs/releasing.md#what-a-v0x-release-promises) states which surfaces are meant to stay
stable once releases exist, and [Announcing Changes](docs/releasing.md#announcing-changes) how a change is announced.

## Reporting a Problem

- A vulnerability is reported privately, as [SECURITY.md](SECURITY.md) describes. Do not open a public issue for it.
- For everything else, open an [issue](https://github.com/syntaxir/syntaxir/issues/new/choose) with the template that
  fits.

## Making a Change

A change of the language or of the runtime behavior updates its [specification](spec/README.md) and guides together with
the code. Generated files come only from their generators.

[Development](docs/development.md) states how the repository is built, which checks a change needs and what every test
must do, and [Commit Messages](docs/commit-messages.md) the form of a commit. SyntaxIR is under the
[Apache-2.0 license](LICENCE).
