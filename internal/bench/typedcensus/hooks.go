//go:build sxir_typedcensus

package main

import sxirruntime "syntaxir.dev/sxir/pkg/runtime"

// This file stands in for the hooks.go that the command bench/typed-census supplies by an overlay
// with a generated parser, which replaces it: it declares the hooks with no parser, so that the
// package builds and vets under its tag on its own. A program built from it fails (run).

// parseValue is ParseValue of the parser, which the overlay supplies.
func parseValue(string, ...sxirruntime.ParseOption) (any, error) { return nil, errNoParser }

// built is the number of typed values that the last ParseValue built, which the overlay supplies.
func built() int { return 0 }

// hooked reports whether the overlay supplied the hooks.
const hooked = false
