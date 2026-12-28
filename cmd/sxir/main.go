// Command sxir is a command-line tool for working with SyntaxIR grammars.
//
// Usage:
//
//	sxir parse -g grammar.sxir [-s main] [-i input] [-f json|sexpr] [-stream] [-unit u] [-backend b] [-source-info] [-default-value] [-optimize profile] [-opt names] [-no-opt names] [-missing-tokens n] [-no-recovery] [-max-compute n] [-max-memory n] [-max-input n] [-max-depth n]
//	sxir test -f suite.json [-format text|json] [-backend closure,bytecode] [-equivalence] [-update] [-optimize profile] [-opt names] [-no-opt names] [-missing-tokens n] [-no-recovery] [-max-compute n] [-max-memory n] [-max-input n] [-max-depth n]
//	sxir fmt [-w] [-l] [-check] [-syntax] [grammar.sxir ...]
//	sxir convert [-to sxir|json] [-o output] grammar.sxir|grammar.json
//	sxir gen -g grammar.sxir -module path -o dir [-pkg name] [-lib embed|import|only] [-s main] [-types] [-document] [-stream] [-recognize] [-observability] [-no-limits] [-typed-only] [-recognize-only] [-nodoc] [-max-depth n] [-source-info] [-default-value] [-expectations] [-optimize profile] [-opt names] [-no-opt names] [-print-before passes] [-print-after passes] [-print-changed] [-verify-each] [-stats] [-time-passes] [-opt-bisect-limit n] [-print-pipeline]
//	sxir gen -lang ts -g grammar.sxir -o dir [-lib embed|import|only] [-lib-module specifier] [-s main] [-types] [-document] [-stream] [-typed-only] [-recognize] [-recognize-only] [-observability] [-no-limits] [-max-depth n] [-source-info] [-default-value] [-expectations] [-optimize profile] [-opt names] [-no-opt names] [-print-before passes] [-print-after passes] [-print-changed] [-verify-each] [-stats] [-time-passes] [-opt-bisect-limit n] [-print-pipeline]
//	sxir gen -lang go,ts -g grammar.sxir -o dir [-go.o dir] [-ts.o dir] [-go.flag value] [-ts.flag value] [flags of both targets]
//	sxir compile -g grammar.sxir [-s main] [-mode parse|recognize|document] [-source-info] [-default-value] [-optimize profile] [-opt names] [-no-opt names] -o grammar.sxirc
//	sxir trace -g grammar.sxir [-s main] [-i input] [-show-depth n] [-rule name] [-failures] [-f text|json] [-optimize profile] [-opt names] [-no-opt names] [-missing-tokens n] [-no-recovery] [-max-compute n] [-max-memory n] [-max-input n] [-max-depth n]
//	sxir profile -g grammar.sxir [-s main] [-i input] [-sort column] [-n rows] [-f text|json] [-optimize profile] [-opt names] [-no-opt names] [-missing-tokens n] [-no-recovery] [-max-compute n] [-max-memory n] [-max-input n] [-max-depth n]
//	sxir explain -g grammar.sxir [-s main] [-i input] [-n calls] [-optimize profile] [-opt names] [-no-opt names] [-missing-tokens n] [-no-recovery] [-max-compute n] [-max-memory n] [-max-input n] [-max-depth n]
//	sxir lint -g grammar.sxir [-s main] [-f text|json] [-disable checks] [-strict] [-classify] [-list]
//	sxir sample -g grammar.sxir [-s main] [-n 10] [-seed N] [-max-depth D] [-max-repeat R] [-max-len L] [-budget B]
//	            [-coverage] [-invalid] [-f lines|json]
//	sxir schema -g grammar.sxir [-s main] [-all-rules] [-o schema.json]
//	sxir schema diff [-s main] [-all-rules] [-f text|json] before after
//	sxir edit-fuzz -g grammar.sxir [-s main] [-backend names] [-unit names] [-seed N] [-corpus path] [-sequences n]
//	               [-operations n] [-save-failures dir] [-minimize] [-max-attempts n] [-missing-tokens n] [-no-recovery] [-max-compute n] [-max-memory n] [-max-input n] [-max-depth n]
//	sxir edit-fuzz -g grammar.sxir -replay sequence.json [-minimize] [-save-failures dir] [-max-compute n] [-max-memory n] [-max-input n] [-max-depth n]
//	sxir lsp [-missing-tokens n] [-no-recovery]
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	igen "syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/diagnostic"
	"syntaxir.dev/sxir/internal/driver"
	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/driver/generate"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/runtime/engine"
	syntaxfmt "syntaxir.dev/sxir/internal/syntax/fmt"
	"syntaxir.dev/sxir/pkg/compiler"
	"syntaxir.dev/sxir/pkg/grammar"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

const usage = `usage: sxir <command> [flags] [arguments]

Commands:

  parse -g <grammar> [-s <rule>] [-i <input>] [-f json|sexpr] [-stream] [-recognize]
        [-unit codepoints|bytes] [-backend closure|bytecode|bytecode-iterative] [-source-info]
        [-default-value] [-optimize <profile>] [-opt <names>] [-no-opt <names>]
        [-missing-tokens <n>] [-no-recovery]
        [-max-compute <n>] [-max-memory <n>] [-max-input <n>] [-max-depth <n>]
      Parse the input with a grammar and print the syntax tree. Without -i,
      the input is read from standard input. -source-info also prints the
      rule of each node and the names of captures. -default-value drops
      value actions and declared rule types (predicates still run) and
      prints the default node tree. -recognize checks the syntax without
      building a tree and prints ok if the input matches. -max-compute,
      -max-memory, -max-input and -max-depth bound the parse: see Limits below.

  test -f <suite.json> [-format text|json] [-backend <names>] [-equivalence] [-update]
       [-optimize <profile>] [-opt <names>] [-no-opt <names>]
       [-missing-tokens <n>] [-no-recovery] [-max-compute <n>] [-max-memory <n>] [-max-input <n>] [-max-depth <n>]
      Run a versioned JSON fixture suite. Outcomes distinguish accepted,
      recovered, and rejected parses; selected backend equivalence is reported
      separately. -update refreshes node and location goldens for one backend.

  fmt [-w] [-l] [-check] [-syntax] [<file.sxir> ...]
      Format SyntaxIR source files, keeping comments. Without files, standard
      input is formatted. -w rewrites the files in place; -l lists the
      files whose formatting differs. -check lists them too and exits with
      status 1 if there are any, or 2 if a file cannot be formatted.
      -syntax prints a simplified syntax view and cannot be combined with
      -w, -l or -check.

  convert [-to sxir|json] [-o <file>] <grammar>
      Convert a grammar between SyntaxIR source and JSON. -to defaults to the
      other format of the input.

  gen -g <grammar> -module <import path> -o <dir> [-pkg <package>] [-lib embed|import|only] [-s <rule>] [-types]
        [-document] [-stream] [-recognize] [-observability] [-no-limits] [-typed-only] [-recognize-only] [-max-depth <n>] [-nodoc] [-source-info] [-default-value]
        [-expectations] [-optimize <profile>] [-opt <names>] [-no-opt <names>]
        [-print-before <passes>] [-print-after <passes>] [-print-changed] [-verify-each] [-stats]
        [-time-passes] [-opt-bisect-limit <n>] [-print-pipeline]
  gen -lib only -o <dir>
  gen -lang ts -g <grammar> -o <dir> [-lib embed|import|only] [-lib-module <specifier>] [-s <rule>] [-types]
        [-document] [-stream] [-typed-only] [-recognize] [-recognize-only] [-observability] [-no-limits] [-max-depth <n>] [-source-info] [-default-value]
        [-expectations] [-optimize <profile>] [-opt <names>] [-no-opt <names>]
        [-print-before <passes>] [-print-after <passes>] [-print-changed] [-verify-each] [-stats]
        [-time-passes] [-opt-bisect-limit <n>] [-print-pipeline]
  gen -lang ts -lib only -o <dir>
  gen -lang go,ts -g <grammar> -o <dir> [-go.o <dir>] [-ts.o <dir>] [-go.<flag> <value>]
        [-ts.<flag> <value>] [the flags above]
      Generate a Go parser (or, with -lang ts, TypeScript modules) from a
      grammar. -lang lists the languages to generate, each at most once.
      With several, -o is a parent directory and each language writes to
      a subdirectory named after it, unless -go.o or -ts.o names its own;
      the grammar is compiled once for all of them. -g, -s, -source-info,
      -default-value, the optimization flags and the debugging flags apply
      to the whole generation. A flag of the generated code applies to
      every listed language, and its form qualified by a language, such
      as -go.types or -ts.max-depth, to that language only, winning over
      the unqualified flag. -module, -pkg and -nodoc apply to Go and
      -lib-module to TypeScript. A flag that a listed language does not
      support, such as -stream with ts, is an error that names its
      qualified form. If any target fails, no target writes a file. With
      -lib only, -lang go,ts writes the library of each language. A Go parser is a package: parser.go, api.go and, with
      -lib embed (the default), a copy of the library in internal/libgo,
      all written below the directory -o (created if missing). -module is
      the import path of that package; the package name is its last element
      without a major version suffix, or -pkg. -lib import makes the
      parser import syntaxir.dev/sxir/pkg/runtime/libgo instead, and needs only
      -pkg or -module. Either way the parser imports the runtime packages
      under syntaxir.dev/sxir/pkg/runtime.
      -lib only writes just internal/libgo, to refresh a package generated
      with embed; it takes no grammar and no other generation flags. A file in -o that lacks the "Code generated by sxir"
      header is never overwritten, and earlier generated files that the
      new mode does not produce are removed. A TypeScript parser is the
      files parser.ts, with -types types.ts, and, with -lib embed (the
      default), lib.ts, a copy of the library that does not depend on
      the grammar, all written to -o. -lib import leaves lib.ts out and
      imports the library from the module -lib-module (required), such as
      ../shared/lib.ts; -lib only writes just lib.ts, to share it
      or to refresh the copy. With
      -types, types for the grammar's types and ParseValue (parseValue in TypeScript),
      which returns the result as typed values, are generated too.
      -document adds an incremental Document; with -types it also provides
      Document.ParseValue (parseValue in TypeScript). With -no-limits the
      Document runs without budget charges.
      -stream adds Go ParseStream, which reads an io.Reader and passes each
      committed element of the start rule's #stream repetition to a callback.
      It cannot be combined with -types or -lang ts.
      -observability emits opt-in rule tracing and profiling for Go batch
      parsing and Documents, and TypeScript batch parsing, including typed
      entry points.
      Generated parsers have limit controls by default: they support
      WithContext, WithComputeReport and finite Compute and Memory limits
      (in TypeScript the signal and computeReport options and finite
      compute and memory limits) and apply the default limits to a parse
      that sets none. -no-limits generates the ordinary form instead: it
      is smaller and faster, WithContext is not exported, the generated
      code does not spend budget, and a parse that passes any of those
      options fails. The Input and Depth limits work either way. A
      parser has one form only: generate a second parser with the other
      setting to have both.
      -typed-only generates only the typed entry points (ParseValue and its
      siblings; parseValue in TypeScript), without Parse and ParseRule. It
      needs -types and cannot be combined with -document or -stream. -recognize-only generates
      only Recognize, without Parse, ParseRule or typed entry points; it
      cannot be combined with -types, -typed-only, -document or -stream.
      With -recognize, Recognize (recognize in TypeScript) checks
      input without building a tree.
      -nodoc leaves out the package comment
      of the Go code, for a package documented in another file; TypeScript
      output has no package comment, so it is rejected with -lang ts. -max-depth
      sets the generated default nested recursive rule-call limit (0 selects 100000).
      -source-info makes the parser record the rule of each node and the
      names of captures. -default-value drops value actions and declared
      rule types, so the parser returns the default node tree; it cannot be
      combined with -types. -expectations makes the parser record what a
      syntax error expects. -optimize selects an optimization profile
      (speed, memory or size); -opt and -no-opt turn single optimizations
      on, off or to a count after the profile is applied. No
      optimization option changes what the parser returns: "sxir gen -h"
      lists the profiles, the optimizations and the pass names.
      -print-after writes the Core IR or Code IR to standard error after
      the named steps and passes, -print-before before the named passes,
      -print-changed after each pass that changed it, -verify-each
      verifies it after every pass, and -stats and -time-passes write the
      statistics and times of the passes after the build. -print-pipeline
      writes the pass pipeline of the build before it: its steps in order,
      the required ones marked with !, and headers with the options of the
      build. They debug the generator and change no generated file. -opt-bisect-limit n runs
      only the first n runs of optional passes and reports each decision,
      to find the pass that breaks a parser; it generates once, keeping
      rules that a build would leave out. Their output is not stable and
      may change in any version.

  compile -g <grammar> [-s <rule>] [-mode parse|recognize|document] [-source-info] [-default-value]
          [-optimize <profile>] [-opt <names>] [-no-opt <names>] -o <file.sxirc>
      Compile a grammar and save the bytecode of one mode. The result runs
      on the bytecode backends as the <grammar> of parse, trace, profile
      and explain, for the parses of its mode only: parse (the default)
      serves parse and parse -stream; recognize serves parse -recognize;
      document serves trace, profile and explain. The commands that need
      the grammar itself (convert, gen, lint, sample, schema) take the
      source. A compiled grammar given as <grammar> is saved again only in
      its own mode. With -source-info, its parses record
      the rule of each node and the names of captures. With -default-value,
      value actions and declared rule types are dropped (predicates still
      run), so its parses return the default node tree.

  trace -g <grammar> [-s <rule>] [-i <input>] [-show-depth <n>] [-rule <name>]
        [-failures] [-f text|json] [-unit u] [-backend b] [-optimize <profile>] [-opt <names>] [-no-opt <names>]
        [-missing-tokens <n>] [-no-recovery]
        [-max-compute <n>] [-max-memory <n>] [-max-input <n>] [-max-depth <n>]
      Parse the input and print every rule call as an indented call tree
      with positions, results and memo hits (-f json: one event per line).
      -show-depth hides calls nested deeper than n below the top call shown.

  profile -g <grammar> [-s <rule>] [-i <input>] [-sort <column>] [-n <rows>]
        [-f text|json] [-unit u] [-backend b] [-optimize <profile>] [-opt <names>] [-no-opt <names>]
        [-missing-tokens <n>] [-no-recovery]
        [-max-compute <n>] [-max-memory <n>] [-max-input <n>] [-max-depth <n>]
      Parse the input and print the cost of each rule, with hints on where
      the grammar does more work than it needs to.

  explain -g <grammar> [-s <rule>] [-i <input>] [-n <calls>] [-unit u] [-backend b]
          [-optimize <profile>] [-opt <names>] [-no-opt <names>] [-missing-tokens <n>] [-no-recovery]
          [-max-compute <n>] [-max-memory <n>] [-max-input <n>] [-max-depth <n>]
      Parse the input and, for a syntax error, print the rule calls that
      recorded what it says was expected, each with the calls it was
      nested in.

  lint -g <grammar> [-s <rule>] [-f text|json] [-disable <checks>] [-strict]
       [-classify] [-list]
      Report likely mistakes in a grammar: alternatives and expressions
      that can never match or have no effect, unused captures and rules,
      and shapes that slow down incremental parsing. Fails if an error is
      found (with -strict, also a warning). -classify also classifies the
      cost of the grammar from the start rule and runs the super-linear
      check. -list lists the checks.

  sample -g <grammar> [-s <rule>] [-n <count>] [-seed <n>] [-max-depth <d>]
         [-max-repeat <r>] [-max-len <bytes>] [-budget <steps>] [-coverage] [-invalid]
         [-f lines|json]
      Generate distinct inputs that the grammar accepts, for tests and fuzz
      corpora, each printed as a quoted string on its own line. -coverage
      prefers rules and alternatives not exercised yet and reports what was
      missed; -invalid generates near-miss inputs that the grammar rejects.

  schema -g <grammar> [-s <rule>] [-all-rules] [-o <file>]
  schema diff [-s <rule>] [-all-rules] [-f text|json] <before> <after>
      Print the output schema of a grammar as JSON, without parsing an input.
      By default the schema holds the start rule and the rules it calls;
      -all-rules includes every rule and declared type. schema diff compares
      two schemas and prints the added, removed and changed types and rules.
      Each operand is a schema JSON file, as written by schema, or a grammar,
      whose schema is exported with -s and -all-rules. The exit status is 0
      whenever both operands are valid, whether or not they differ.

  edit-fuzz -g <grammar.sxir> [-s <rule>] [-backend <names>] [-unit <names>] [-seed <n>]
            [-corpus <path>] [-sequences <n>] [-operations <n>] [-save-failures <dir>]
            [-minimize] [-max-attempts <n>]
            [-missing-tokens <n>] [-no-recovery] [-max-compute <n>] [-max-memory <n>] [-max-input <n>] [-max-depth <n>]
  edit-fuzz -g <grammar.sxir> -replay <sequence.json> [-minimize] [-save-failures <dir>]
            [-max-compute <n>] [-max-memory <n>] [-max-input <n>] [-max-depth <n>]
      Apply generated edit, undo and redo sequences to incremental Documents
      and compare each checkpoint with a fresh parse, on every backend and
      unit unless limited. A failing sequence is saved as a JSON file that
      -replay runs exactly; -minimize also saves a shortened sequence that
      fails the same way. The limits apply to every Document and fresh parse; a
      saved sequence does not record them, so pass them again to -replay.

  lsp [-missing-tokens <n>] [-no-recovery]
      Run a Language Server Protocol server for .sxir files on standard
      input and output, for editors: diagnostics, formatting, go to
      definition, references, hover, rename and completion.

Optimization: gen, parse, test, compile, trace, profile and explain take
-optimize, -opt and -no-opt, with the same meaning: the optimization profile
and single optimizations that the grammar is compiled under. No setting
changes what a parser returns. A compiled grammar (.sxirc) holds the bytecode
that its own setting built, so a command given one takes none of them.

Recovery: parse, test, trace, profile, explain, edit-fuzz and lsp take -missing-tokens
and -no-recovery. -missing-tokens inserts up to that many missing #missing literals in
an invalid input. -no-recovery parses with recovery off: #recover and #missing do
nothing, and it takes precedence over -missing-tokens. edit-fuzz saves both in a
sequence, so -replay takes neither.

Limits: parse, test, trace, profile, explain and edit-fuzz take -max-compute,
-max-memory, -max-input and -max-depth. -max-compute bounds the cost of a parse in
units; 0, the default, selects max(2^20, 1024 times the input length).
-max-memory bounds the bytes of storage the parser holds for the parse; 0, the
default, sets no bound. -max-input bounds the length of the input in the
position unit; 0, the default, sets no bound.
-max-depth bounds the nesting of recursive rule calls; 0, the default, selects
100000 on every backend. Each also takes the word unlimited,
which disables the limit; an unlimited depth needs bytecode-iterative. A parse
that reaches a limit prints the message of the limit error and exits with
status 1, like any other failure.

A <grammar> is SyntaxIR source (.sxir), a grammar in JSON (.json), or, for
parse, trace, profile, explain and compile, a grammar compiled with sxir
compile (.sxirc). A file with another extension is JSON when its first
character other than white space is {, and SyntaxIR source otherwise.

Run "sxir <command> -h" for the flags of a command.`

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "sxir:", err)
		var c exitCoder
		if errors.As(err, &c) {
			os.Exit(c.ExitCode())
		}
		os.Exit(1)
	}
}

// exitCoder is an error that selects the exit status of the command.
type exitCoder interface {
	error
	ExitCode() int
}

// exitError is an error with an exit status other than 1.
type exitError struct {
	err  error
	code int
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }
func (e *exitError) ExitCode() int { return e.code }

// run runs the command of args. A list of syntax errors that it returns names each mistake once.
func run(args []string, stdin io.Reader, stdout io.Writer) error {
	err := runCommand(args, stdin, stdout)
	if list, ok := err.(value.SyntaxErrors); ok {
		return diagnostic.Mistakes(list)
	}
	return err
}

func runCommand(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", usage)
	}
	switch args[0] {
	case "parse":
		return runParse(args[1:], stdin, stdout)
	case "test":
		return testCmd(args[1:], stdout)
	case "gen":
		return genCmd(args[1:], stdout)
	case "compile":
		return compileCmd(args[1:])
	case "fmt":
		return fmtCmd(args[1:], stdin, stdout)
	case "convert":
		return convertCmd(args[1:], stdout)
	case "trace":
		return traceCmd(args[1:], stdin, stdout)
	case "profile":
		return profileCmd(args[1:], stdin, stdout)
	case "explain":
		return explainCmd(args[1:], stdin, stdout)
	case "sample":
		return sampleCmd(args[1:], stdout)
	case "lsp":
		return lspCmd(args[1:], stdin, stdout)
	case "lint":
		return lintCmd(args[1:], stdout)
	case "edit-fuzz":
		return editFuzzCmd(args[1:], stdout)
	case "schema":
		return schemaCmd(args[1:], stdout)
	}
	return fmt.Errorf("%s", usage)
}

// parseFlags parses args with fs, allowing flags after positional
// arguments, and returns the positional arguments.
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func fmtCmd(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("fmt", flag.ContinueOnError)
	write := fs.Bool("w", false, "write the result to the file instead of standard output")
	list := fs.Bool("l", false, "list the files whose formatting differs")
	check := fs.Bool("check", false, "list the files whose formatting differs and exit with status 1 if there are any, or 2 if a file cannot be formatted")
	syntaxOnly := fs.Bool("syntax", false, "print a simplified grammar syntax view (cannot combine with -w, -l or -check)")
	files, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if *syntaxOnly && (*write || *list || *check) {
		return errors.New("fmt: -syntax cannot be combined with -w, -l or -check")
	}
	if *check && *write {
		return errors.New("fmt: -check cannot be combined with -w")
	}
	// A check lists the files that differ, counting them.
	var out io.Writer = stdout
	differ := 0
	if *check {
		*list = true
		out = &countingWriter{w: stdout, lines: &differ}
	}
	var errs []error
	if len(files) == 0 {
		if *write {
			return errors.New("fmt: cannot use -w with standard input")
		}
		src, err := io.ReadAll(stdin)
		if err == nil {
			err = formatSourceMode("<standard input>", src, false, *list, *syntaxOnly, out)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	for _, path := range files {
		if err := formatFileMode(path, *write, *list, *syntaxOnly, out); err != nil {
			errs = append(errs, err)
		}
	}
	err = errors.Join(errs...)
	switch {
	case !*check:
		return err
	case err != nil:
		return &exitError{err, 2}
	case differ > 0:
		return fmt.Errorf("fmt: %s not formatted; run sxir fmt -w", plural(differ, "file"))
	}
	return nil
}

// countingWriter counts the lines written through it.
type countingWriter struct {
	w     io.Writer
	lines *int
}

func (c *countingWriter) Write(p []byte) (int, error) {
	*c.lines += bytes.Count(p, []byte("\n"))
	return c.w.Write(p)
}

func formatFile(path string, write, list bool, stdout io.Writer) error {
	return formatFileMode(path, write, list, false, stdout)
}

func formatFileMode(path string, write, list, syntaxOnly bool, stdout io.Writer) error {
	if filepath.Ext(path) != ".sxir" {
		return fmt.Errorf("%s: fmt formats only SyntaxIR source files (.sxir); use sxir convert for JSON grammars; a compiled grammar holds no source", path)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return formatSourceMode(path, src, write, list, syntaxOnly, stdout)
}

// formatSource formats the SyntaxIR source src read from name. It rewrites
// name if write is set, lists name if list is set and the result differs
// from src, and otherwise writes the result to stdout.
func formatSource(name string, src []byte, write, list bool, stdout io.Writer) error {
	return formatSourceMode(name, src, write, list, false, stdout)
}

func formatSourceMode(name string, src []byte, write, list, syntaxOnly bool, stdout io.Writer) error {
	if engine.IsCompiled(src) {
		return fmt.Errorf("%s: a compiled grammar is not SyntaxIR source and holds none; format the grammar source it was compiled from", name)
	}
	if t := bytes.TrimSpace(src); len(t) > 0 && t[0] == '{' {
		return fmt.Errorf("%s: JSON is not SyntaxIR source; use sxir convert to convert it", name)
	}
	g, err := parser.Parse(string(src))
	if err != nil {
		return fileError(name, err)
	}
	var out string
	if syntaxOnly {
		out = syntaxfmt.FormatSyntax(g)
	} else {
		out = syntaxfmt.Format(g)
	}
	changed := out != string(src)
	if list && changed {
		if _, err := fmt.Fprintln(stdout, name); err != nil {
			return err
		}
	}
	if write {
		if !changed {
			return nil
		}
		return writeFormattedFile(name, []byte(out))
	}
	if list {
		return nil
	}
	_, err = io.WriteString(stdout, out)
	return err
}

// writeFormattedFile stages a complete replacement beside the symlink-resolved
// target. Failed staging leaves the source intact; replacing a hard-linked name
// leaves the other links pointing to the previous content.
func writeFormattedFile(name string, data []byte) error {
	path, err := filepath.EvalSymlinks(name)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s: cannot replace a non-regular file", name)
	}
	// Preserve the permission check that an in-place write performs, even
	// when the containing directory would allow replacing a read-only file.
	target, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	if err := target.Close(); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".sxir-fmt-*")
	if err != nil {
		return err
	}
	temp := f.Name()
	defer func() {
		f.Close()
		os.Remove(temp)
	}()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Chmod(info.Mode().Perm()); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(temp, path)
}

func convertCmd(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("convert", flag.ContinueOnError)
	to := fs.String("to", "", "output format, sxir or json (default: the other format of the input)")
	output := fs.String("o", "", "output file (default: standard output)")
	paths, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(paths) != 1 {
		return errors.New("convert: expected one grammar file")
	}
	path := paths[0]
	var target grammar.Encoding
	switch *to {
	case "sxir":
		target = grammar.EncodingSXIR
	case "json":
		target = grammar.EncodingJSON
	case "":
		// The other encoding of the input, decided as Load decides it.
		from, err := fileSource(path).Decide()
		if err != nil {
			return sourceError(path, "convert", err)
		}
		target = grammar.EncodingJSON
		if from == grammar.EncodingJSON {
			target = grammar.EncodingSXIR
		}
	default:
		return fmt.Errorf("convert: unknown format %q (want sxir or json)", *to)
	}
	out, err := grammar.Convert(fileSource(path), target)
	if err != nil {
		return sourceError(path, "convert", err)
	}
	if *output == "" {
		_, err = stdout.Write(out)
		return err
	}
	return os.WriteFile(*output, out, 0o644)
}

// fileError prefixes each line of err (one per error when there are several) with the name of
// the file it is about. Lines with a position ("line:col: ...") are joined to the name with a
// colon alone, like compiler messages.
func fileError(name string, err error) error {
	lines := strings.Split(err.Error(), "\n")
	for i, l := range lines {
		if l != "" && l[0] >= '0' && l[0] <= '9' {
			lines[i] = name + ":" + l
		} else {
			lines[i] = name + ": " + l
		}
	}
	return &wrappedError{msg: strings.Join(lines, "\n"), err: err}
}

// wrappedError is an error with a rewritten message that still unwraps to the original.
type wrappedError struct {
	msg string
	err error
}

func (e *wrappedError) Error() string { return e.msg }
func (e *wrappedError) Unwrap() error { return e.err }

// compiledNeedsSource is the error of a command that needs the grammar source given the compiled
// grammar at path.
func compiledNeedsSource(path, command string) error {
	return fmt.Errorf("%s: a compiled grammar holds only the bytecode of one mode; %s needs the grammar source (.sxir or .json)", path, command)
}

// loadGrammar reads the grammar source at path for command, which needs the grammar itself and
// so rejects a compiled grammar.
func loadGrammar(path, command string) (*ast.Grammar, error) {
	g, err := grammar.Load(fileSource(path))
	if err != nil {
		return nil, sourceError(path, command, err)
	}
	return g, nil
}

// fileSource is the grammar source of the file at path.
func fileSource(path string) grammar.Source {
	return grammar.FromFS(os.DirFS(filepath.Dir(path)), filepath.Base(path))
}

// sourceError is the error of loading the grammar source at path (see fileSource) for command:
// it names path as the user gave it.
func sourceError(path, command string, err error) error {
	var pathErr *fs.PathError
	switch {
	case errors.Is(err, grammar.ErrCompiled):
		return compiledNeedsSource(path, command)
	case errors.As(err, &pathErr):
		return &fs.PathError{Op: pathErr.Op, Path: path, Err: pathErr.Err}
	}
	return fileError(path, err)
}

// loadSourceParser compiles the grammar source at path for command, starting at the rule start
// (the grammar's default start rule if empty); see loadGrammar.
func loadSourceParser(path, start, command string) (*engine.Parser, error) {
	g, err := loadGrammar(path, command)
	if err != nil {
		return nil, err
	}
	p, err := entry.CompileParser(g, start, entry.Options{})
	if err != nil {
		return nil, fileError(path, err)
	}
	return p, nil
}

func runParse(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("parse", flag.ContinueOnError)
	grammarPath := fs.String("g", "", "grammar file (.sxir, .json, or .sxirc)")
	start := fs.String("s", "", "start rule name (default: the one saved in a .sxirc, otherwise the grammar's default start rule)")
	input := fs.String("i", "", "input string (default: standard input)")
	format := fs.String("f", "json", "output format: json or sexpr")
	stream := fs.Bool("stream", false, "print each #stream element of the start rule on its own line as soon as it matches")
	unitName := fs.String("unit", "codepoints", "unit of positions: codepoints or bytes")
	recognize := fs.Bool("recognize", false, "check the syntax of the input without building a tree, and print ok if it matches the grammar")
	backendName := fs.String("backend", "", "execution backend: closure, bytecode, or bytecode-iterative (default: chosen for the grammar)")
	sourceInfo := fs.Bool("source-info", false, "record the rule of each node and the names of captures, and print them")
	defaultValue := fs.Bool("default-value", false, "drop value actions and declared rule types, and print the default node tree (predicates still run)")
	optFlags := registerOptimizeFlags(fs)
	var lim limitFlags
	lim.register(fs)
	var recovery recoveryFlags
	recovery.register(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *recognize && *stream {
		return fmt.Errorf("-recognize and -stream cannot be used together")
	}
	if *grammarPath == "" {
		return fmt.Errorf("-g is required")
	}
	flags, err := compileFlags{sourceInfo: *sourceInfo, defaultValue: *defaultValue}.withOptimize(optFlags)
	if err != nil {
		return err
	}
	p, err := loadParser(*grammarPath, *start, flags)
	if err != nil {
		return err
	}
	if *format != "json" && *format != "sexpr" {
		return fmt.Errorf("unknown format %q", *format)
	}
	var unit engine.ParseOption
	switch *unitName {
	case "codepoints":
		unit = engine.WithUnit(sxirinput.CodePoints)
	case "bytes":
		unit = engine.WithUnit(sxirinput.Bytes)
	default:
		return fmt.Errorf("unknown unit %q", *unitName)
	}
	var backend engine.ParseOption
	switch *backendName {
	case "":
		backend = engine.WithBackend(engine.DefaultBackend)
	case "closure":
		backend = engine.WithBackend(engine.Closure)
	case "bytecode":
		backend = engine.WithBackend(engine.Bytecode)
	case "bytecode-iterative":
		backend = engine.WithBackend(engine.BytecodeIterative)
	default:
		return fmt.Errorf("unknown backend %q", *backendName)
	}
	opts := append([]engine.ParseOption{unit, backend, lim.option(), engine.WithExpectations()}, recovery.options()...)
	if *stream {
		var r io.Reader = stdin
		if isFlagSet(fs, "i") {
			r = strings.NewReader(*input)
		}
		return p.ParseStream(r, func(n value.Node) error {
			if *format == "sexpr" {
				_, err := fmt.Fprintln(stdout, n)
				return err
			}
			return json.NewEncoder(stdout).Encode(n)
		}, opts...)
	}
	src := *input
	if !isFlagSet(fs, "i") {
		b, err := io.ReadAll(stdin)
		if err != nil {
			return err
		}
		src = string(b)
	}
	if *recognize {
		if _, err := p.Parse(src, append(opts, engine.WithRecognize())...); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "ok")
		return nil
	}
	node, perr := p.Parse(src, opts...)
	if !node.IsValid() {
		return perr
	}
	// Print the tree even if the parser recovered from errors, and then
	// return the error.
	switch *format {
	case "sexpr":
		_, err = fmt.Fprintln(stdout, node)
	case "json":
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		err = enc.Encode(node)
	default:
		return fmt.Errorf("unknown format %q", *format)
	}
	if err != nil {
		return err
	}
	return perr
}

// compileFlags are the flags that choose how a grammar is compiled.
type compileFlags struct {
	sourceInfo, defaultValue bool
	// optimize is the optimization setting, and optimizeGiven reports that the command line set it.
	optimize      compiler.Optimize
	optimizeGiven bool
}

// withOptimize returns f with the optimization setting of the flags o.
func (f compileFlags) withOptimize(o optimizeFlags) (compileFlags, error) {
	s, err := o.setting()
	if err != nil {
		return compileFlags{}, err
	}
	f.optimize, f.optimizeGiven = s, o.given()
	return f, nil
}

// options returns the compile options of the flags.
func (f compileFlags) options() (entry.Options, error) {
	var o entry.Options
	o.Compile.SourceInfo, o.Compile.DefaultValue = f.sourceInfo, f.defaultValue
	s, err := generate.Settings(igen.GenOptions{Optimize: f.optimize.Profile, Opt: f.optimize.Values, NoOpt: f.optimize.Off})
	if err != nil {
		return entry.Options{}, err
	}
	o.Settings = s
	return o, nil
}

func isFlagSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

// genDiagnostics receives what the debugging flags of sxir gen write; tests replace it.
var genDiagnostics io.Writer = os.Stderr

func genCmd(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	grammarPath := fs.String("g", "", "grammar file (.sxir or .json)")
	lang := fs.String("lang", "go", "languages of the generated code, separated by commas: go, ts (TypeScript) or both; with several, -o is a parent directory with a directory per language, and -go.<flag> and -ts.<flag> set a flag for one language")
	fs.String("pkg", "", "package name of the generated code (Go; default: the last element of -module without a major version suffix)")
	fs.String("module", "", "import path of the generated Go package")
	fs.String("lib", "embed", "how generated code reaches the library: embed (a copy: internal/libgo in Go, lib.ts in TypeScript), import (syntaxir.dev/sxir/pkg/runtime/libgo in Go; the module of -lib-module in TypeScript) or only (just the embedded copy)")
	fs.String("lib-module", "", "module specifier a TypeScript parser imports its library from with -lib import, such as ../shared/lib.ts")
	start := fs.String("s", "", "start rule of the generated Parse function (default: the grammar's default start rule)")
	fs.String("o", "", "output directory")
	fs.Bool("types", false, "also generate typed values and ParseValue (parseValue in TypeScript)")
	fs.Bool("document", false, "also generate an incremental Document (typed ParseValue with -types)")
	fs.Bool("stream", false, "also generate the stream of the start rule's #stream repetition: Go ParseStream and Iterate (and their typed forms with -types), TypeScript createStream")
	fs.Bool("observability", false, "emit opt-in rule tracing and profiling for Go and TypeScript batch parsing, Documents and streams, including typed entry points")
	fs.Bool("expectations", false, "generate a parser that records what a syntax error expects (the expected list and @error messages); without it the error reports only the farthest failure position")
	fs.String("charge-units", "", "internal: a variant of the logical compute units for their tests and measurements")
	fs.Bool("no-limits", false, "generate the ordinary form of the parser, without limit controls: it is smaller and faster, and a parse that passes a context, a compute report or a finite Compute or Memory limit (in TypeScript a signal, a computeReport or a finite compute or memory limit) fails")
	fs.Bool("typed-only", false, "generate only the typed entry points (ParseValue and siblings), without Parse and ParseRule; Recognize stays with -recognize (needs -types)")
	fs.Bool("recognize-only", false, "generate only Recognize, without Parse, ParseRule or typed entry points (not with -types, -typed-only, -document or -stream)")
	fs.Bool("recognize", false, "also generate Recognize, which checks input without building a tree")
	fs.Int("max-depth", 0, "generated default nested recursive rule-call limit (0 selects 100000)")
	fs.Bool("nodoc", false, "leave out the package comment (Go)")
	sourceInfo := fs.Bool("source-info", false, "make the generated parser record the rule of each node and the names of captures")
	defaultValue := fs.Bool("default-value", false, "make the generated parser drop value actions and declared rule types and return the default node tree (incompatible with -types)")
	optFlags := registerOptimizeFlags(fs)
	printAfter := fs.String("print-after", "", "write the IR to standard error after the named steps and passes, separated by commas: elaborate and the Core passes print the Core IR of each table, flowlower, the Flow passes and flow-finish each function printed from Flow IR, execlower, trivia-skips and the Exec passes each function printed from Exec IR; a pass that does not apply to the parser prints nothing: "+strings.Join(driver.PrintNames(), ", "))
	printBefore := fs.String("print-before", "", "write the IR to standard error before the runs of the named passes, separated by commas, as -print-after writes it; the required steps are no passes to print before: "+strings.Join(driver.PrintBeforeNames(), ", "))
	printChanged := fs.Bool("print-changed", false, "write the IR to standard error after each pass that changed it, and once before the first change of each unit what the pass received")
	verifyEach := fs.Bool("verify-each", false, "verify the IR after every pass and step, so that an error names the first pass that broke it")
	stats := fs.Bool("stats", false, "write to standard error, after the build, the statistics of each pass that ran: units it ran on, units it changed, its counters and the applications of its patterns")
	optBisectLimit := fs.Int("opt-bisect-limit", 0, "run only the runs of optional passes, and the applications of their patterns, numbered up to n in pipeline order, skip the later ones and write each decision to standard error; the required steps always run, and the generator generates once")
	printPipeline := fs.Bool("print-pipeline", false, "write to standard error, before the build, the pass pipeline of the build as text: its steps in order, the required ones marked with !, the patterns of each pass, and headers with the options of the build")
	timePasses := fs.Bool("time-passes", false, "write to standard error, after the build, the time of each pass and step that ran, summed over its units, with its share of the total")
	for _, lang := range []string{"go", "ts"} {
		for _, name := range genLangFlags[lang] {
			qualify(fs, lang, name)
		}
	}
	hideFlags(fs, "charge-units", "go.charge-units")
	if err := fs.Parse(args); err != nil {
		return err
	}
	langs, err := genLangs(*lang)
	if err != nil {
		return err
	}
	// The qualified flags of a language that is not listed.
	var unlisted error
	fs.Visit(func(f *flag.Flag) {
		if l, _, ok := strings.Cut(f.Name, "."); ok && !slices.Contains(langs, l) && unlisted == nil {
			unlisted = fmt.Errorf("-%s is a flag of the %s target, and -lang does not list %s", f.Name, l, l)
		}
	})
	if unlisted != nil {
		return unlisted
	}
	several := len(langs) > 1
	targets := make([]genTarget, len(langs))
	for i, l := range langs {
		t := genTarget{lang: l, v: func(name string) any { return genFlag(fs, l, name) }}
		if t.mode, err = parseGenLib(t.str("lib")); err != nil {
			return err
		}
		t.dir = t.str("o")
		if several && !isFlagSet(fs, l+".o") && t.dir != "" {
			t.dir = filepath.Join(t.dir, l)
		}
		if err := t.check(fs, several); err != nil {
			if several {
				err = fmt.Errorf("target %s: %w", l, err)
			}
			return err
		}
		targets[i] = t
	}
	// Every target that generates a parser reads -g, which -lib only rejects, so a mix is rejected
	// above already; the rule is kept here as the invariant the writes below rely on.
	for _, t := range targets[1:] {
		if (t.mode == libOnly) != (targets[0].mode == libOnly) {
			return fmt.Errorf("-lib only writes the library of every listed language or of none")
		}
	}
	optimize, err := optFlags.setting()
	if err != nil {
		return err
	}
	printAfterNames, err := driver.ParsePrintAfter(*printAfter)
	if err != nil {
		return fmt.Errorf("-print-after: %w", err)
	}
	printBeforeNames, err := driver.ParsePrintBefore(*printBefore)
	if err != nil {
		return fmt.Errorf("-print-before: %w", err)
	}
	var bisectLimit *int
	if isFlagSet(fs, "opt-bisect-limit") {
		if *optBisectLimit < 0 {
			return fmt.Errorf("-opt-bisect-limit: the limit %d is negative", *optBisectLimit)
		}
		bisectLimit = optBisectLimit
	}
	debug := genDebug(compiler.Debug{
		PrintBefore: printBeforeNames, PrintAfter: printAfterNames, PrintChanged: *printChanged,
		VerifyEach: *verifyEach, Stats: *stats, TimePasses: *timePasses, OptBisectLimit: bisectLimit,
		PrintPipeline: *printPipeline,
	})
	if v, ok := optimize.Values[typedlower.TypedLowering]; ok && v != 0 && !slices.Contains(optimize.Off, typedlower.TypedLowering) {
		for _, t := range targets {
			if t.lang == "go" && t.mode != libOnly && t.on("types") && t.on("document") {
				fmt.Fprintf(genDiagnostics, "sxir gen: %s has no effect on a parser with typed Documents, whose memo keeps the values of rules in the form of the runtime\n", typedlower.TypedLowering)
			}
		}
	}
	files := make([][]compiler.File, len(targets))
	if targets[0].mode == libOnly {
		for i, t := range targets {
			if t.lang == "ts" {
				files[i], err = compiler.GenerateTypeScriptLib()
			} else {
				files[i], err = compiler.GenerateLibGo(t.str("module"))
			}
			if err != nil {
				return err
			}
		}
		return writeTargets(targets, files)
	}
	opts := []compiler.Option{
		compiler.WithStart(*start),
		compiler.WithOptimize(optimize),
		compiler.WithDebug(debug),
	}
	if *defaultValue {
		opts = append(opts, compiler.WithDefaultValue())
	}
	if *sourceInfo {
		opts = append(opts, compiler.WithSourceInfo())
	}
	configs := make([]compiler.Target, len(targets))
	for i, t := range targets {
		if configs[i], err = t.config(); err != nil {
			return err
		}
	}
	generated, err := compiler.Generate(fileSource(*grammarPath), configs, opts...)
	if err != nil {
		return sourceError(*grammarPath, "gen", err)
	}
	for i, g := range generated {
		files[i] = g.Files
	}
	return writeTargets(targets, files)
}

// genLangFlags are the flags of sxir gen that configure one target, by the languages that take
// them: each has the qualified form -<lang>.<flag>, which applies to that language only and wins
// over the unqualified flag. The unqualified form applies to every listed language that takes it.
var genLangFlags = map[string][]string{
	"go": {"o", "lib", "types", "document", "stream", "observability", "expectations", "charge-units", "no-limits",
		"typed-only", "recognize-only", "recognize", "max-depth", "module", "pkg", "nodoc"},
	"ts": {"o", "lib", "types", "document", "stream", "observability", "expectations", "no-limits", "typed-only", "recognize", "recognize-only", "max-depth", "lib-module"},
}

// hideFlags leaves the named flags of fs out of its usage (-h), which lists the others as the default
// usage does. The flags still parse: they are internal ones that the repository's generators and
// tests pass, and the command reference generated from -h does not publish them.
func hideFlags(fs *flag.FlagSet, names ...string) {
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Usage of %s:\n", fs.Name())
		shown := flag.NewFlagSet(fs.Name(), flag.ContinueOnError)
		shown.SetOutput(fs.Output())
		fs.VisitAll(func(f *flag.Flag) {
			if !slices.Contains(names, f.Name) {
				shown.Var(f.Value, f.Name, f.Usage)
				shown.Lookup(f.Name).DefValue = f.DefValue // Var takes the current value, which parsing may have set
			}
		})
		shown.PrintDefaults()
	}
}

// qualify defines the flag -<lang>.<name> of fs, of the type and default of the flag -name.
func qualify(fs *flag.FlagSet, lang, name string) {
	f := fs.Lookup(name)
	usage := fmt.Sprintf("-%s for the %s target only, over -%s", name, map[string]string{"go": "Go", "ts": "TypeScript"}[lang], name)
	switch v := f.Value.(flag.Getter).Get().(type) {
	case bool:
		fs.Bool(lang+"."+name, v, usage)
	case int:
		fs.Int(lang+"."+name, v, usage)
	case string:
		fs.String(lang+"."+name, v, usage)
	default:
		panic(fmt.Sprintf("sxir gen: the flag -%s has no qualified form", name))
	}
}

// genFlag returns the value of the target flag name for the language lang: the qualified flag if it
// is set, and otherwise the flag name.
func genFlag(fs *flag.FlagSet, lang, name string) any {
	if isFlagSet(fs, lang+"."+name) {
		return fs.Lookup(lang + "." + name).Value.(flag.Getter).Get()
	}
	return fs.Lookup(name).Value.(flag.Getter).Get()
}

// genLangs returns the languages that the value of -lang lists, each at most once.
func genLangs(list string) ([]string, error) {
	var langs []string
	for _, l := range strings.Split(list, ",") {
		switch {
		case l != "go" && l != "ts":
			return nil, fmt.Errorf("unknown language %q (want go or ts)", l)
		case slices.Contains(langs, l):
			return nil, fmt.Errorf("-lang lists %s twice", l)
		}
		langs = append(langs, l)
	}
	return langs, nil
}

// genTarget is a target of sxir gen: its language, its library mode, its output directory and the
// values of its target flags (v).
type genTarget struct {
	lang string
	mode genLib
	dir  string
	v    func(name string) any
}

func (t genTarget) str(name string) string { return t.v(name).(string) }
func (t genTarget) on(name string) bool    { return t.v(name).(bool) }

// set reports whether the flag name of t, in either form, is set.
func (t genTarget) set(fs *flag.FlagSet, name string) bool {
	return isFlagSet(fs, name) || isFlagSet(fs, t.lang+"."+name)
}

// check checks the flags of the target t: what its language and its library mode need and do not
// take. A flag of the other language does not apply to t when several languages are listed.
func (t genTarget) check(fs *flag.FlagSet, several bool) error {
	switch {
	case several:
	case t.lang == "ts" && isFlagSet(fs, "nodoc"):
		return fmt.Errorf("-nodoc leaves out the package comment of Go code; TypeScript output has no package comment, so -nodoc is not supported with -lang ts")
	case t.lang == "ts" && (isFlagSet(fs, "pkg") || isFlagSet(fs, "module")):
		return fmt.Errorf("-pkg and -module are not supported with -lang ts")
	case t.lang == "go" && t.str("lib-module") != "":
		return fmt.Errorf("-lib-module is only supported with -lang ts")
	}
	if t.dir == "" {
		if several {
			return fmt.Errorf("-o (a parent directory) or -%s.o (an output directory) is required", t.lang)
		}
		return fmt.Errorf("-o (an output directory) is required")
	}
	grammar := isFlagSet(fs, "g")
	switch t.lang {
	case "go":
		switch t.mode {
		case libOnly:
			for _, name := range []string{"g", "s", "pkg", "module", "types", "document", "stream", "observability", "no-limits", "typed-only", "recognize-only", "recognize", "max-depth", "nodoc", "source-info", "default-value", "optimize", "opt", "no-opt", "print-before", "print-after", "print-changed", "verify-each", "stats", "time-passes", "opt-bisect-limit", "print-pipeline"} {
				if t.set(fs, name) {
					return fmt.Errorf("-%s cannot be combined with -lib only, which writes just the library", name)
				}
			}
		case libImport:
			if !grammar {
				return fmt.Errorf("-g is required")
			}
			if t.str("module") == "" && t.str("pkg") == "" {
				return fmt.Errorf("-pkg or -module is required")
			}
		default:
			if !grammar {
				return fmt.Errorf("-g is required")
			}
			if t.str("module") == "" {
				return fmt.Errorf("-module (the import path of the generated package) is required with -lib embed")
			}
		}
	case "ts":
		switch t.mode {
		case libOnly:
			for _, name := range []string{"g", "s", "types", "observability", "no-limits", "recognize", "recognize-only", "max-depth", "source-info", "default-value", "lib-module", "optimize", "opt", "no-opt", "print-before", "print-after", "print-changed", "verify-each", "stats", "time-passes", "opt-bisect-limit", "print-pipeline"} {
				if t.set(fs, name) {
					return fmt.Errorf("-%s cannot be combined with -lib only, which writes just the library", name)
				}
			}
		case libImport:
			if !grammar {
				return fmt.Errorf("-g is required")
			}
			if t.str("lib-module") == "" {
				return fmt.Errorf("-lib-module (the module specifier the parser imports the library from) is required with -lib import")
			}
		default:
			if !grammar {
				return fmt.Errorf("-g is required")
			}
			if t.str("lib-module") != "" {
				return fmt.Errorf("-lib-module can only be combined with -lib import")
			}
		}
	}
	return nil
}

// config returns the configuration of the generator for the target t.
func (t genTarget) config() (compiler.Target, error) {
	if t.lang == "ts" {
		return compiler.TSConfig{
			Lib:             t.mode.generated(),
			LibModule:       t.str("lib-module"),
			Types:           t.on("types"),
			Observability:   t.on("observability"),
			NoLimitControls: t.on("no-limits"),
			Expectations:    t.on("expectations"),
			Recognize:       t.on("recognize"),
			TypedOnly:       t.on("typed-only"),
			RecognizeOnly:   t.on("recognize-only"),
			Document:        t.on("document"),
			Stream:          t.on("stream"),
			MaxDepth:        t.v("max-depth").(int),
		}, nil
	}
	// -charge-units is internal: it selects a variant of the logical compute units that the controlled form
	// generates, for the tests and measurements of them.
	var logicalVariant string
	switch u := t.str("charge-units"); u {
	case "":
	case "keep-guards":
		logicalVariant = "keep-guards"
	case "event":
		logicalVariant = "event"
	default:
		return nil, fmt.Errorf("-charge-units: unknown value %q", u)
	}
	return compiler.GoConfig{
		Module:          t.str("module"),
		PackageName:     t.str("pkg"),
		Lib:             t.mode.generated(),
		Types:           t.on("types"),
		Observability:   t.on("observability"),
		NoLimitControls: t.on("no-limits"),
		LogicalVariant:  logicalVariant,
		Expectations:    t.on("expectations"),
		Recognize:       t.on("recognize"),
		MaxDepth:        t.v("max-depth").(int),
		Document:        t.on("document"),
		Stream:          t.on("stream"),
		TypedOnly:       t.on("typed-only"),
		RecognizeOnly:   t.on("recognize-only"),
		OmitPackageDoc:  t.on("nodoc"),
	}, nil
}

// writeTargets writes the files of each target to its directory, after checking the writes of
// every target (planWrite): a target whose directory refuses its files writes nothing for any
// target.
func writeTargets(targets []genTarget, files [][]compiler.File) error {
	writes := make([]*generatedWrite, len(targets))
	for i, t := range targets {
		w, err := planWrite(t.dir, files[i], t.mode, t.lang == "ts")
		if err != nil {
			return err
		}
		writes[i] = w
	}
	for _, w := range writes {
		if err := w.apply(); err != nil {
			return err
		}
	}
	return nil
}

// genDebug returns d, the debugging setting of the debugging flags of sxir gen, writing to
// genDiagnostics when any of its fields writes. genCmd builds d from the flags in one place, one
// field per flag, so the command and a Go program that sets the same fields get the same output.
func genDebug(d compiler.Debug) compiler.Debug {
	if len(d.PrintBefore) > 0 || len(d.PrintAfter) > 0 || d.PrintChanged || d.Stats || d.TimePasses || d.OptBisectLimit != nil || d.PrintPipeline {
		d.Output = genDiagnostics
	}
	return d
}

// genLib is the value of sxir gen -lib: how the generated parser reaches the library (embed or
// import), or only, which writes just the embedded copy of the library.
type genLib int

const (
	libEmbed genLib = iota
	libImport
	libOnly
)

func (m genLib) String() string { return [...]string{"embed", "import", "only"}[m] }

// parseGenLib returns the -lib value named s.
func parseGenLib(s string) (genLib, error) {
	for m := libEmbed; m <= libOnly; m++ {
		if m.String() == s {
			return m, nil
		}
	}
	return 0, fmt.Errorf("unknown library mode %q: want embed, import or only", s)
}

// generated returns the library mode of the generator for m. libOnly generates only the library,
// so its mode is not used.
func (m genLib) generated() compiler.LibMode {
	if m == libImport {
		return compiler.LibImport
	}
	return compiler.LibEmbed
}

// ownedFiles returns the files below dir that a generation in mode owns: it writes them, and
// removes those of an earlier generation that it did not write again. Only mode never touches
// parser.go, api.go or types/types.go, which belong to the parser; the other modes own them and
// the copy of the library in internal/libgo. Other files of the directories are never touched.
func ownedFiles(dir string, mode genLib, ts bool) []string {
	var owned []string
	if ts {
		// A TypeScript parser is parser.ts and, with types, types.ts. The library is lib.ts, which
		// a generation owns unless it imports the library: that library is shared and belongs to
		// whoever generated it with -lib only.
		if mode != libOnly {
			owned = append(owned, filepath.Join(dir, "parser.ts"), filepath.Join(dir, "types.ts"))
		}
		if mode != libImport {
			owned = append(owned, filepath.Join(dir, "lib.ts"))
		}
		return owned
	}
	if mode != libOnly {
		owned = append(owned, filepath.Join(dir, "parser.go"), filepath.Join(dir, "api.go"), filepath.Join(dir, "types", "types.go"))
	}
	lib, _ := filepath.Glob(filepath.Join(dir, "internal", "libgo", "*.go"))
	return append(owned, lib...)
}

// writeGenerated writes files below dir and removes the files of an earlier generation that the
// mode owns (ownedFiles) and did not write again. Every check and read happens before the first
// write (planWrite): it refuses, leaving dir untouched, to replace or remove a file that was not
// generated by sxir, to write through a symbolic link at an owned path or directory, and to
// continue after a file it cannot read.
func writeGenerated(dir string, files []compiler.File, mode genLib, ts bool) error {
	w, err := planWrite(dir, files, mode, ts)
	if err != nil {
		return err
	}
	return w.apply()
}

// generatedWrite is a write of generated files that planWrite checked: the files to write below
// dir and the files of an earlier generation to remove.
type generatedWrite struct {
	dir   string
	files []compiler.File
	stale []string
}

// planWrite checks the write of files below dir by a generation in mode, as writeGenerated
// describes, and returns it without writing or removing anything.
func planWrite(dir string, files []compiler.File, mode genLib, ts bool) (*generatedWrite, error) {
	generated := func(name string) (exists, ours bool, err error) {
		data, err := os.ReadFile(name)
		if errors.Is(err, os.ErrNotExist) {
			return false, false, nil
		}
		if err != nil {
			return false, false, err
		}
		return true, igen.IsGenerated(data), nil
	}
	// notOurs explains why a file that exists at an owned path is not replaced.
	notOurs := func(name string) error {
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		if bytes.HasPrefix(data, []byte("// Code generated by sxir")) {
			return fmt.Errorf("%s was generated by an older sxir, whose header (%q) this sxir does not recognize; delete it and regenerate", name, firstLine(data))
		}
		return fmt.Errorf("%s exists and was not generated by sxir (it lacks the %q header); move it away or choose another -o directory", name, igen.HeaderFor("<version>"))
	}
	// noLink fails if name or a directory of it below dir is a symbolic link.
	noLink := func(name string) error {
		rel, err := filepath.Rel(dir, name)
		if err != nil {
			return err
		}
		cur := dir
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			cur = filepath.Join(cur, part)
			info, err := os.Lstat(cur)
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%s is a symbolic link; sxir does not write through symbolic links, replace it with a regular file or directory", cur)
			}
		}
		return nil
	}
	keep := map[string]bool{}
	for _, f := range files {
		name := filepath.Join(dir, filepath.FromSlash(f.Path))
		keep[name] = true
		if err := noLink(name); err != nil {
			return nil, err
		}
		exists, ours, err := generated(name)
		if err != nil {
			return nil, err
		}
		if exists && !ours {
			return nil, notOurs(name)
		}
	}
	var stale []string
	for _, name := range ownedFiles(dir, mode, ts) {
		if keep[name] {
			continue
		}
		if err := noLink(name); err != nil {
			return nil, err
		}
		if exists, ours, err := generated(name); err != nil {
			return nil, err
		} else if exists && ours {
			stale = append(stale, name)
		}
	}
	return &generatedWrite{dir: dir, files: files, stale: stale}, nil
}

// apply writes the files of w and removes its stale files.
func (w *generatedWrite) apply() error {
	dir, files, stale := w.dir, w.files, w.stale
	for _, f := range files {
		name := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(name, f.Content, 0o644); err != nil {
			return err
		}
	}
	for _, name := range stale {
		if err := os.Remove(name); err != nil {
			return err
		}
	}
	// Directories that the removal emptied.
	for _, sub := range []string{filepath.Join("internal", "libgo"), "internal", "types"} {
		os.Remove(filepath.Join(dir, sub)) // fails, harmlessly, unless empty
	}
	return nil
}

// loadParser creates a parser from the grammar file at path, starting at
// the rule start. A compiled grammar is loaded as is, without being
// compiled again; if start is empty, it keeps the start rule saved in it,
// and other grammars start at main.
func loadParser(path, start string, flags compileFlags) (*engine.Parser, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if engine.IsCompiled(data) {
		p, err := engine.LoadParser(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if flags.sourceInfo && !p.SourceInfo() {
			return nil, fmt.Errorf("%s: the compiled grammar has no source information; compile it with -source-info", path)
		}
		if flags.defaultValue && !p.DefaultValue() {
			return nil, fmt.Errorf("%s: the compiled grammar does not produce default values; compile it with -default-value", path)
		}
		if flags.optimizeGiven {
			return nil, fmt.Errorf("%s: the compiled grammar holds the bytecode that its optimization settings built; pass -optimize, -opt and -no-opt to sxir compile with the grammar source", path)
		}
		if start == "" {
			return p, nil
		}
		return p.WithStart(start)
	}
	g, err := loadGrammar(path, "this command")
	if err != nil {
		return nil, err
	}
	opts, err := flags.options()
	if err != nil {
		return nil, err
	}
	p, err := entry.CompileParser(g, start, opts)
	if err != nil {
		return nil, fileError(path, err)
	}
	return p, nil
}

func compileCmd(args []string) error {
	fs := flag.NewFlagSet("compile", flag.ContinueOnError)
	grammarPath := fs.String("g", "", "grammar file (.sxir, .json, or a .sxirc to save again in its own mode)")
	start := fs.String("s", "", "start rule saved as the default (default: the one saved in a .sxirc, otherwise the grammar's default start rule)")
	output := fs.String("o", "", "output file (.sxirc)")
	modeName := fs.String("mode", "parse", "the parses the result serves: parse, recognize (parse -recognize) or document (Documents, trace, profile)")
	sourceInfo := fs.Bool("source-info", false, "record the rule of each node and the names of captures in parse results")
	defaultValue := fs.Bool("default-value", false, "drop value actions and declared rule types, so parses return the default node tree")
	optFlags := registerOptimizeFlags(fs)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *grammarPath == "" || *output == "" {
		return fmt.Errorf("-g and -o are required")
	}
	m, err := engine.ParseCompiledMode(*modeName)
	if err != nil {
		return fmt.Errorf("compile: %w", err)
	}
	mode := engine.CompiledMode(m)
	flags, err := compileFlags{sourceInfo: *sourceInfo, defaultValue: *defaultValue}.withOptimize(optFlags)
	if err != nil {
		return err
	}
	p, err := loadParser(*grammarPath, *start, flags)
	if err != nil {
		return err
	}
	if have, loaded := p.CompiledMode(); loaded && have != mode {
		return fmt.Errorf("compile: %s: the compiled grammar is in %s mode and is saved again only in that mode: pass -mode %s, or compile the grammar source with -mode %s", *grammarPath, have, have, mode)
	}
	data, err := p.Marshal(mode)
	if err != nil {
		return err
	}
	return os.WriteFile(*output, data, 0o644)
}

// firstLine returns the first line of data, without its line ending.
func firstLine(data []byte) string {
	line, _, _ := bytes.Cut(data, []byte("\n"))
	return string(bytes.TrimSuffix(line, []byte("\r")))
}

// profileHelp describes the optimization profiles for the usage of -optimize: each name with what it is for.
func profileHelp() string {
	var parts []string
	for _, name := range driver.Profiles() {
		parts = append(parts, name+" ("+driver.ProfileDoc(name)+")")
	}
	return strings.Join(parts, "; ")
}
