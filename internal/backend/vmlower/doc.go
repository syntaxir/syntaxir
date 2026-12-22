// Package vmlower is the lowering from the Flow stage of Code IR to bytecode. It selects the
// instructions of each rule from the operations of its Flow body, translates the functions of an
// Action module to the action programs that the runtime evaluates, and assembles the bytecode
// module from the run-time program of a checked grammar and its planned table (Input). It reads
// only that input and does not import the compiler that checks the grammar.
package vmlower
