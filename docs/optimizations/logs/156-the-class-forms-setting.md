# 156. The Class-Forms Setting

- **Status**: Adopted
- **Date**: 2026-11-28
- **Mechanisms**: [M020](../mechanisms/M020-character-class-tests.md)
- **Flags**: `class-forms`
- **Decides**: `class-forms` adopted

## Problem and Mechanism

The engines do not test a character against a class by walking the class's ranges. The closure engine compares a
class of one or two ranges against constants that the test captures, and tests the characters below 128 of a larger
class with a bitmap (record 031). The VMs build a 128-bit mask of each class when they load a module and test the
characters below 128 with it (record 017). Neither form had a control, so their effect could not be compared or
bisected from the same source.

The mechanism now has a control of each kind, by backend:

- On the closure engine, the build of the parser decides the form of each class, and the setting `class-forms` off
  tests every class by a walk of its ranges. Each class of the Core module is one site, numbered in the order of the
  module's classes, so a bisection can turn off a single class.
- On the recursive and the iterative VM, the masks are built when a module is loaded, not when it is compiled: a
  compiled module would otherwise have to carry the choice, which needs a format change for a reference comparison.
  The control is the reference build tag `sxir_reference_class_masks`, under which the VMs build no masks and walk
  the ranges for every character. Its witness is the corpus case `class forms` of the backend-claims test, whose
  results and units the reference transcript compares with those of the default build.

Generated Go and TypeScript parsers print a class as the chain of its range comparisons and have no mask form to
turn off. The membership tables of lean typed Go carry an ASCII bitset as their representation; they are the class
tables of M160, which `class-tables` controls.

## Reproduction

On `b6afa62c6` with the build settings and this change (Go 1.27.1, Apple M3 Max):

```sh
go test -run 'TestBackendClaims$|TestBuildSettings' ./internal/testing/opttest
go test -tags sxir_long -run 'TestBackendClaims$/class-forms' ./internal/testing/opttest
hack/test-reference-tags.sh sxir_reference_class_masks
```

The first command checks that the setting changes the closure parser of its witness and that the engines give the
same results and units with it off. The second checks over the whole corpus that it changes no other backend's
parser. The third tests the tree under the reference tag and compares the VMs' transcript with that of the default
build.

## Axes Measured

| Axis | Workloads | Result |
|:--|:--|:--|
| Time | — | Not measured. Parse time needs a measurement window, and the next window times the setting and the reference build. Record 031 measured the closure forms, before they had a control, at 1.2–4.9% faster full parses and 1.6–9.4% faster recognition; record 017 measured the VM masks at 1.3–4.6% faster recognition |
| Results, units | The corpus of the backend-claims test | Identical with the setting off and in the reference build |
| Generated Go and TypeScript | The corpus of the backend-claims test | Unchanged: the setting acts on the closure engine only |

The settings part of the metrics measures generated parsers, which the setting does not change, so it has no figures
for it.

## Decision

Adopted in every profile, where it stays on, and the VMs keep their masks by default. The forms are the ones that
records 031 and 017 measured as faster, and the comparison found no difference in results or units. A measurement
window times the setting and the reference build within each profile.
