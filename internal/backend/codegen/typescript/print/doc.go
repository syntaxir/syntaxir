// Package print generates TypeScript parsers: the code of a grammar's rules (Generate), the
// TypeScript backend of Exec IR that prints it, and lib.ts, the library of generated parsers,
// assembled from the sources in internal/backend/codegen/typescript/lib.
//
// The package is not split by size: most of its files are end-to-end tests of generated parsers, so
// its file count measures tests, not code.
package print
