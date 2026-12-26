package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// readyMadeAPIMarker precedes the table that says which entry points each ready-made parser has.
const readyMadeAPIMarker = "<!-- alpha-parsers API -->"

// readyMadePages are the pages that describe the ready-made parsers.
var readyMadePages = []string{"docs/guide/ready-made-parsers.md", "docs/cookbook/ready-made-parsers.md"}

var (
	// readyMadeSelectorRe matches an inline code span that names something of a ready-made parser's package.
	readyMadeSelectorRe = regexp.MustCompile("`(cel|csv|cue|duckdb|golang|json|python|typescript|xml|yaml)\\.([A-Z]\\w*)[^`]*`")
	// readyMadeRowRe matches a row of the table of the functions that a user of each parser calls.
	readyMadeRowRe = regexp.MustCompile("^\\|[^|]*\\| `alpha-parsers/(\\w+)` \\|(.*)\\|$")
	codeNameRe     = regexp.MustCompile("`([A-Z]\\w*)`")
)

// checkReadyMadeAPI compares what the pages say about the functions of the ready-made parsers with the declarations in
// the checkout at alpha: every name the pages give as one of a parser's package is declared there, and the table after
// readyMadeAPIMarker says for each parser which entry points it has.
func checkReadyMadeAPI(t *testing.T, alpha string) {
	declared := map[string]map[string]bool{}
	of := func(pkg string) map[string]bool {
		if declared[pkg] == nil {
			declared[pkg] = exportedNames(t, filepath.Join(alpha, pkg))
		}
		return declared[pkg]
	}
	tableRows := 0
	for _, rel := range readyMadePages {
		data, err := os.ReadFile(filepath.Join("..", rel))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(data), "\n")
		var header []string
		inTable := false
		for i, line := range lines {
			for _, m := range readyMadeSelectorRe.FindAllStringSubmatch(line, -1) {
				if !of(m[1])[m[2]] {
					t.Errorf("%s:%d: package %s declares no %s", rel, i+1, m[1], m[2])
				}
			}
			if m := readyMadeRowRe.FindStringSubmatch(line); m != nil {
				for _, name := range codeNameRe.FindAllStringSubmatch(m[2], -1) {
					if !of(m[1])[name[1]] {
						t.Errorf("%s:%d: package %s declares no %s", rel, i+1, m[1], name[1])
					}
				}
			}
			switch {
			case line == readyMadeAPIMarker:
				inTable, header = true, nil
			case !inTable:
			case !strings.HasPrefix(line, "|"):
				inTable = false
			case header == nil:
				header = tableCells(line)
			case !strings.HasPrefix(line, "|:"):
				cells := tableCells(line)
				if len(cells) != len(header) {
					t.Fatalf("%s:%d: %d cells under %d headings", rel, i+1, len(cells), len(header))
				}
				tableRows++
				for c := 1; c < len(cells); c++ {
					want := "no"
					if of(cells[0])[header[c]] {
						want = "yes"
					}
					if cells[c] != want {
						t.Errorf("%s:%d: %s of %s: the table says %q, the package says %q", rel, i+1, header[c], cells[0], cells[c], want)
					}
				}
			}
		}
	}
	if tableRows != 10 {
		t.Errorf("the table after %s has %d parsers, want 10", readyMadeAPIMarker, tableRows)
	}
}

// tableCells returns the cells of a Markdown table row, without their backquotes.
func tableCells(line string) []string {
	var cells []string
	for _, c := range strings.Split(strings.Trim(line, "|"), "|") {
		cells = append(cells, strings.Trim(strings.TrimSpace(c), "`"))
	}
	return cells
}

// exportedNames returns the exported functions, types, constants and variables of the package in dir.
func exportedNames(t *testing.T, dir string) map[string]bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no Go files in %s: %v", dir, err)
	}
	names := map[string]bool{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.IsExported() {
					names[d.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						if s.Name.IsExported() {
							names[s.Name.Name] = true
						}
					case *ast.ValueSpec:
						for _, n := range s.Names {
							if n.IsExported() {
								names[n.Name] = true
							}
						}
					}
				}
			}
		}
	}
	return names
}
