//go:build sxir_settingsprobe

package main

// This file stands in for the apis.go that the overlay of the settings part of bench/metrics supplies
// with a generated parser, which replaces it: it declares apis and parseValue with no parser, so that
// the package builds and vets under its tag on its own. A program built from it measures nothing and
// fails (run).

// apis are the APIs of the parser, by name: none without the overlay.
var apis = map[string]func(string) error{}

// parseValue is ParseValue of the parser, which the overlay supplies.
func parseValue(string) (any, error) { return nil, errNoParser }
