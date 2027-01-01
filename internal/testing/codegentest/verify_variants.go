package codegentest

import "syntaxir.dev/sxir/internal/backend/codegen/common"

// VerifyVariant is an option set with which the per-pass verification tests generate every corpus
// grammar. The ordinary set comes first; the others select passes that only a mode or an optimization
// runs, so that those passes are verified after every pass too. Stream applies only to grammars that
// use a #stream repetition (the tests check the source for it).
type VerifyVariant struct {
	Name   string
	Opts   common.GenOptions
	Stream bool
	// Go restricts the variant to the Go parsers: it turns on a step that only their pipeline has.
	Go bool
	// Long moves the variant to the long tier (build tag sxir_long), which runs it in the
	// TestCorpusVerifiesEveryPassLong tests, so that the default tier stays within its time.
	Long bool
	// Counter names a counter of the statistics of the build (common.Debug.Stats) that at least one grammar of the
	// corpus must raise with the options, so that the variant fails if no grammar reaches what it is for.
	Counter string
}

// VerifyVariants returns the option sets of the per-pass verification tests. The tests set the
// package name, the start rule and Debug.VerifyEach themselves. The default tier runs the ordinary
// set and Optimize "size", which sets class-tables to 5 (driver profile "size"), so it reaches the
// class-tables pass with the shipped value. The other variants are long: class-tables at the
// opt-in threshold 2, Recognize, Document, Stream, typed-lowering, which holds the values of
// Operators Rules in registers, typed-lowering with observability, which lowers the typed table
// and its traced copy but leaves the operand lines of Operators Rules as they are, and a parser
// without typed-lowering, which the other sets have on by default.
func VerifyVariants() []VerifyVariant {
	return []VerifyVariant{
		{Name: "ordinary", Opts: common.GenOptions{Types: true, TypedOnly: true}},
		{Name: "size", Opts: common.GenOptions{Types: true, TypedOnly: true, Optimize: "size"}},
		{Name: "class-tables", Opts: common.GenOptions{Types: true, TypedOnly: true, Opt: map[string]int{"class-tables": 2}}, Long: true},
		{Name: "recognize", Opts: common.GenOptions{Types: true, TypedOnly: true, Recognize: true}, Long: true},
		{Name: "document", Opts: common.GenOptions{Types: true, Document: true}, Long: true},
		{Name: "stream", Opts: common.GenOptions{Types: true, Stream: true}, Stream: true, Long: true},
		{Name: "typed-lowering", Opts: common.GenOptions{Types: true, TypedOnly: true, Opt: map[string]int{"typed-lowering": 1}}, Go: true, Long: true, Counter: "operators-rules"},
		{Name: "typed-lowering, observability", Opts: common.GenOptions{Types: true, TypedOnly: true, Observability: true, Opt: map[string]int{"typed-lowering": 1}}, Go: true, Long: true},
		{Name: "no typed-lowering", Opts: common.GenOptions{Types: true, TypedOnly: true, Opt: map[string]int{"typed-lowering": 0}}, Go: true, Long: true},
	}
}

// TSRefused maps the corpus cases that the TypeScript backend refuses by design to the text of the
// refusal. The TypeScript per-pass test asserts the refusal instead of verifying these cases.
var TSRefused = map[string]string{
	"testdata/typed/spanname.sxir": "cannot be generated for TypeScript",
}
