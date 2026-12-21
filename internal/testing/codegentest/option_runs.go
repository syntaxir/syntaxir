package codegentest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// OptionVariant is a variant of the parsers of GeneratedOptionRuns: the generator options, and a change
// of the generated source, if Mutate is not nil, for negative controls.
type OptionVariant struct {
	Gen    common.GenOptions
	Mutate func([]byte) []byte
}

// GeneratedOptionRuns builds the Go parser of the grammar src, with typed values, once for each variant
// of variants, all in one program against the copy of the library in the module directory lib
// (LibCopy, LibCopyWith), and returns for each the results of every input of inputs under each parse
// option of options, one line each, in that order: the node, the error and the compute units of the
// node parse (Parse), of the typed parse (ParseValue) and of the recognition (Recognize), and for a
// variant generated with a Document, those of the node and the typed parse of a new Document of the
// input and of its parses after an edit that inserts "1+" in the middle (or at the start of an input that is not ASCII).
// An option is the Go text of a list of expressions of type sxirruntime.ParseOption, which may name the
// packages sxirinput (pkg/runtime/input) and instrument (pkg/runtime/instrument), or "" for none. A
// variant's Package, Start, Recognize, Types and Lib are set here.
func GeneratedOptionRuns(t *testing.T, goBin, lib, src string, variants []OptionVariant, options, inputs []string) []string {
	t.Helper()
	g, err := compiletest.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", GoModAt("codegentest", lib))
	var imports, parsers, opts strings.Builder
	for k, variant := range variants {
		o := variant.Gen
		o.Package, o.Start, o.Recognize, o.Types = fmt.Sprintf("v%d", k), "main", true, true
		o.Lib, o.Module = common.LibImport, "codegentest/"+o.Package
		files, err := Generate(t, g, o)
		if err != nil {
			t.Fatalf("variant %d: %v", k, err)
		}
		for _, f := range files {
			if variant.Mutate != nil {
				f.Content = variant.Mutate(f.Content)
			}
			write(o.Package+"/"+f.Path, string(f.Content))
		}
		document := ""
		if o.Document {
			document = fmt.Sprintf(` + " document: " + document(s, o, func(s string, o []sxirruntime.ParseOption) (*documentParse, error) {
			d, err := %[1]s.NewDocument(s, o...)
			if err != nil {
				return nil, err
			}
			return &documentParse{d.Parse, func(o ...sxirruntime.ParseOption) (any, error) { return d.ParseValue(o...) }, d.Edit}, nil
		})`, o.Package)
		}
		fmt.Fprintf(&imports, "\t%s \"codegentest/%[1]s\"\n", o.Package)
		fmt.Fprintf(&parsers, `	func(s string, o []sxirruntime.ParseOption) string {
		var n, v, r uint64
		node, err := %[1]s.Parse(s, append(o, sxirruntime.WithComputeReport(&n))...)
		val, verr := %[1]s.ParseValue(s, append(o, sxirruntime.WithComputeReport(&v))...)
		rerr := %[1]s.Recognize(s, append(o, sxirruntime.WithComputeReport(&r))...)
		return show(node, err, n) + " value: " + show(val, verr, v) + " recognize: " + show(nil, rerr, r)%[2]s
	},
`, o.Package, document)
	}
	for _, o := range options {
		if o == "" {
			opts.WriteString("\tnil,\n")
			continue
		}
		fmt.Fprintf(&opts, "\t{%s},\n", o)
	}
	write("main.go", `package main

import (
	"encoding/json"
	"fmt"
	"os"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
`+imports.String()+`)

var (
	_ = sxirinput.Bytes
	_ instrument.TraceEvent
	_ sxirvalue.Node
	_ = document
)

var parsers = []func(string, []sxirruntime.ParseOption) string{
`+parsers.String()+`}

var options = [][]sxirruntime.ParseOption{
`+opts.String()+`}

// documentParse is a generated Document: its node parse, its typed parse and its edit.
type documentParse struct {
	parse func(...sxirruntime.ParseOption) (sxirvalue.Node, error)
	value func(...sxirruntime.ParseOption) (any, error)
	edit  func(start, end int, text string) error
}

// document parses a new Document of s, edits it and parses it again, each time with its node parse
// and its typed parse.
func document(s string, o []sxirruntime.ParseOption, open func(string, []sxirruntime.ParseOption) (*documentParse, error)) string {
	d, err := open(s, o)
	if err != nil {
		return show(nil, err, 0)
	}
	both := func() string {
		var n, v uint64
		node, err := d.parse(sxirruntime.WithComputeReport(&n))
		val, verr := d.value(sxirruntime.WithComputeReport(&v))
		return show(node, err, n) + " value: " + show(val, verr, v)
	}
	out := both()
	at := len(s) / 2
	for _, c := range s {
		if c >= 0x80 {
			at = 0
		}
	}
	if err := d.edit(at, at, "1+"); err != nil {
		return out + " edit: " + err.Error()
	}
	return out + " after an edit: " + both()
}

func show(v any, err error, units uint64) string {
	b, jerr := json.Marshal(v)
	if jerr != nil {
		b = []byte(jerr.Error())
	}
	e := ""
	if err != nil {
		e = err.Error()
	}
	return fmt.Sprintf("%s %q units=%d", b, e, units)
}

func main() {
	var inputs []string
	data, _ := os.ReadFile(os.Args[1])
	json.Unmarshal(data, &inputs)
	for k, parse := range parsers {
		for i, o := range options {
			for _, s := range inputs {
				fmt.Printf("%d\toption %d %q: %s\n", k, i, s, parse(s, append([]sxirruntime.ParseOption(nil), o...)))
			}
		}
	}
}
`)
	data, err := json.Marshal(inputs)
	if err != nil {
		t.Fatal(err)
	}
	write("inputs.json", string(data))
	cmd := childexec.Command(goBin, "run", ".", "inputs.json")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	return splitVariantLines(t, string(out), len(variants))
}
