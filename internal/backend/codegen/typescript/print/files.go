package print

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code/exec/library"
)

// TsGeneratedHeader starts every generated TypeScript file. The command line tool removes stale
// files of an earlier generation only if they start with it.
func TsGeneratedHeader() string { return common.Header() + "\n\n" }

// tsLibFileName is the file that holds the library: in the library source, and next to the parser
// (LibEmbed).
const tsLibFileName = "lib.ts"

// tsEmbeddedLibSpecifier is how parser.ts and types.ts import the library they sit next to. The .ts
// extension is the file's own name, which libraries that strip types resolve as it is.
const tsEmbeddedLibSpecifier = "./lib.ts"

// tsTypesSpecifier is how parser.ts imports types.ts.
const tsTypesSpecifier = "./types.ts"

// tsPublicLib lists the library declarations that parser.ts re-exports: the names a user of the
// parser sees. The other exports of lib.ts are the contract between the library and the code
// generated from a grammar.
var tsPublicLib = strings.Fields(`
	Value Unit CodePoints Bytes NodeField NodeJSON Node marshal SyntaxError SyntaxErrors ParseResult
	ParseOptions Limits ParseInterruptionKind ParseInterruptionError Unlimited
	TraceKind TraceEvent TraceFunction SkipReason Profile CallSite SkipReasonCount RuleProfile ProfileSnapshot`)

// tsPublicControls lists the library declarations of the limit controls that parser.ts re-exports
// unless generated with -no-limits.
var tsPublicControls = strings.Fields(`CancellationSignal ComputeReport`)

// tsPublicStream lists the library declarations of the push stream that parser.ts re-exports when
// generated with -stream.
var tsPublicStream = strings.Fields(`Stream StreamResult StreamState StreamOptions TruncatedSyntaxErrors`)

// tsPublicMissing lists the library declarations of missing-token insertion that parser.ts
// re-exports for a grammar with #missing, whose parses accept a positive ParseOptions.missingTokens.
var tsPublicMissing = strings.Fields(`MissingTokenLimitError`)

// substituteMethods replaces methods of the library's classes in the library source src by the
// printed methods ms: each method, with the comment lines before it, from its first line at the class
// body's indentation to the closing brace at that indentation. The printed methods are indented for a
// class declared at the top level; a class that a layer of the parser declares in its function
// (trackedLayer, observedLayer) is indented one level more, and so are its printed methods.
func substituteMethods(src string, ms []tsMethod) string {
	for _, m := range ms {
		if m.Decl {
			continue
		}
		indent, i := "", -1
		for _, in := range []string{"  ", "    "} {
			head := "\n" + in + m.Name + "("
			if j := strings.Index(src, head); j >= 0 {
				if i >= 0 || strings.Count(src, head) != 1 {
					panic("tsgen: the library has not exactly one method " + m.Name)
				}
				indent, i = in, j
			}
		}
		if i < 0 {
			panic("tsgen: the library has not exactly one method " + m.Name)
		}
		start := i + 1
		for {
			j := strings.LastIndex(src[:start-1], "\n") + 1
			if !strings.HasPrefix(src[j:start-1], indent+"//") {
				break
			}
			start = j
		}
		closing := "\n" + indent + "}\n"
		k := strings.Index(src[i:], closing)
		if k < 0 {
			panic("tsgen: the method " + m.Name + " of the library has no closing brace at the class body's indentation")
		}
		end := i + k + len(closing)
		text := m.Text
		if extra := indent[2:]; extra != "" {
			lines := strings.Split(text, "\n")
			for n, l := range lines {
				if l != "" {
					lines[n] = extra + l
				}
			}
			text = strings.Join(lines, "\n")
		}
		src = src[:start] + text + src[end:]
	}
	return src
}

// tsFiles assembles the files of a parser with the features fs from the code generated from the
// grammar (body), the declarations of its types (types, empty without opts.Types) and the library's
// compositions specialized for fs (specialized, which must hold the requests of LibraryRequests), for a
// grammar with #missing if missing. With shake, the library a LibEmbed parser carries keeps only what
// the parser's files name (shakeLib).
func tsFiles(opts common.GenOptions, fs common.FeatureSet, missing, shake bool, specialized *library.Library, refs libRef, body, types string) ([]common.GeneratedFile, error) {
	want, err := LibraryRequests(fs)
	if err != nil {
		return nil, err
	}
	var methods []library.Request
	if specialized != nil {
		if methods, _, err = libraryFuncs(specialized); err != nil {
			return nil, err
		}
	}
	if specialized == nil || !slices.EqualFunc(want, methods, func(a, b library.Request) bool {
		return a.Fn == b.Fn && a.Name == b.Name && slices.Equal(a.On, b.On)
	}) {
		return nil, fmt.Errorf("internal error: the TypeScript library is not specialized for the features of the parser")
	}
	lib, err := loadLib(opts.TSLib, fs, specialized, refs)
	if err != nil {
		return nil, err
	}
	spec := tsEmbeddedLibSpecifier
	if opts.Lib == common.LibImport {
		spec = opts.LibModule
	}
	var files []common.GeneratedFile
	var parser strings.Builder
	parser.WriteString(TsGeneratedHeader())
	parser.WriteString("// A parser generated from a SyntaxIR grammar; see parse below. It imports its runtime.\n\n")
	parser.WriteString("/* eslint-disable */\n\n")
	used := tsIdentifiers(body)
	exports := lib.exports
	var names []string
	for name := range used {
		if _, ok := exports[name]; ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	parser.WriteString("import {" + tsImportNames(names, exports) + "} from " + TsString(spec) + ";\n")
	if types != "" {
		parser.WriteString("import type * as Types from " + TsString(tsTypesSpecifier) + ";\n")
	}
	parser.WriteString("\n// The names of the library that users of the parser need.\n")
	var values, typs []string
	public := slices.Clone(tsPublicLib)
	if !opts.NoLimitControls {
		public = append(public, tsPublicControls...)
	}
	if opts.Stream {
		public = append(public, tsPublicStream...)
	}
	if missing {
		public = append(public, tsPublicMissing...)
	}
	for _, name := range public {
		export := name
		if opts.NoLimitControls && (name == "ParseOptions" || name == "StreamOptions" || name == "Limits") {
			// Without limit controls the options have no cancellation, and the limits no compute limit.
			export = "Plain" + name + " as " + name
			name = "Plain" + name
		}
		if exports[name] {
			typs = append(typs, export)
		} else {
			values = append(values, export)
		}
	}
	if len(values) > 0 {
		parser.WriteString("export {" + strings.Join(values, ", ") + "} from " + TsString(spec) + ";\n")
	}
	if len(typs) > 0 {
		parser.WriteString("export type {" + strings.Join(typs, ", ") + "} from " + TsString(spec) + ";\n")
	}
	if types != "" {
		// parser.ts stays the single entry point: the types of the grammar are exported from it too.
		parser.WriteString("\n// The types of the grammar.\nexport type * from " + TsString(tsTypesSpecifier) + ";\n")
	}
	parser.WriteString("\n")
	parser.WriteString(body)
	files = append(files, common.GeneratedFile{Path: "parser.ts", Content: []byte(parser.String())})
	if types != "" {
		var t strings.Builder
		t.WriteString(TsGeneratedHeader())
		t.WriteString("// The types of a SyntaxIR grammar, as the typed parseValue of parser.ts returns them.\n\n")
		t.WriteString("/* eslint-disable */\n\n")
		t.WriteString("import type {Node as RuntimeNode} from " + TsString(spec) + ";\n\n")
		t.WriteString(types)
		files = append(files, common.GeneratedFile{Path: "types.ts", Content: []byte(t.String())})
	}
	if opts.Lib != common.LibImport {
		text := lib.text
		if shake {
			roots := make([]string, len(files))
			for i, f := range files {
				roots[i] = string(f.Content)
			}
			if text, err = shakeParsed(lib.libParsed(), roots); err != nil {
				return nil, err
			}
		}
		files = append([]common.GeneratedFile{{Path: tsLibFileName, Content: []byte(text)}}, files...)
	}
	return files, nil
}

// tsImportNames renders the names of an import list; names only used as types are imported as types.
func tsImportNames(names []string, exports map[string]bool) string {
	parts := make([]string, len(names))
	for i, name := range names {
		if exports[name] {
			parts[i] = "type " + name
		} else {
			parts[i] = name
		}
	}
	return strings.Join(parts, ", ")
}

// tsIdentifiers returns the identifiers that code uses: those outside comments and strings (the
// parts of template literals included) that do not follow a dot, which only names a property.
func tsIdentifiers(code string) map[string]bool {
	ids := map[string]bool{}
	// braces counts, for each open template literal substitution, the unclosed braces inside it.
	var braces []int
	i := 0
	template := func() {
		// i is after a backtick or a closing brace of a substitution: read template text.
		for i < len(code) {
			switch code[i] {
			case '\\':
				i += 2
			case '`':
				i++
				return
			case '$':
				if i+1 < len(code) && code[i+1] == '{' {
					i += 2
					braces = append(braces, 0)
					return
				}
				i++
			default:
				i++
			}
		}
	}
	for i < len(code) {
		c := code[i]
		switch {
		case c == '/' && i+1 < len(code) && code[i+1] == '/':
			for i < len(code) && code[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(code) && code[i+1] == '*':
			j := strings.Index(code[i+2:], "*/")
			if j < 0 {
				return ids
			}
			i += j + 4
		case c == '"' || c == '\'':
			i++
			for i < len(code) && code[i] != c {
				if code[i] == '\\' {
					i++
				}
				i++
			}
			i++
		case c == '`':
			i++
			template()
		case c == '{':
			if n := len(braces); n > 0 {
				braces[n-1]++
			}
			i++
		case c == '}':
			if n := len(braces); n > 0 {
				if braces[n-1] == 0 {
					braces = braces[:n-1]
					i++
					template()
					continue
				}
				braces[n-1]--
			}
			i++
		default:
			r, size := utf8.DecodeRuneInString(code[i:])
			if r == '_' || r == '$' || unicode.IsLetter(r) {
				j := i + size
				for j < len(code) {
					r, size := utf8.DecodeRuneInString(code[j:])
					if r != '_' && r != '$' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
						break
					}
					j += size
				}
				// A property name follows a dot, but a spread (...x) names a variable.
				prop := i > 0 && code[i-1] == '.' && !(i > 2 && code[i-2] == '.' && code[i-3] == '.')
				if !prop {
					ids[code[i:j]] = true
				}
				i = j
				continue
			}
			if unicode.IsDigit(r) {
				// A number, including its suffixes and exponent: not an identifier.
				for i < len(code) && (unicode.IsLetter(rune(code[i])) || unicode.IsDigit(rune(code[i])) || code[i] == '_' || code[i] == '.') {
					i++
				}
				continue
			}
			i += size
		}
	}
	return ids
}
