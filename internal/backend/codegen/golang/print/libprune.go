package print

import (
	"bytes"
	"container/list"
	"crypto/sha256"
	"fmt"
	goast "go/ast"
	"go/format"
	goparser "go/parser"
	"go/scanner"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
)

// The copy of the library that a parser carries (LibEmbed) holds only what the parser can run. The
// library names each feature's code with a guard on the constant usedFeatures (features.go), which
// the checked-in library sets to every feature. The copy sets it to the features of the parser
// (common.ParserFeatures), drops the statements whose guard is then false, and then drops the
// declarations that nothing kept names. Neither step decides a feature: the guards follow the one
// analysis, and the second step follows only names.
//
// A guard is an if statement whose condition is a conjunction with a conjunct of the form
// usedFeatures&featureX != 0. Such a statement is replaced by its else branch when X is not a
// feature of the parser. The library writes guards so that the statement can go: a variable that
// only the guarded statement reads is declared inside it.
//
// A declaration is kept when kept text names it, the text of the parser included: names are
// lexical, as the Go scanner reads identifiers (comments and strings do not keep anything), so a
// declaration that the compiler needs is always kept. A method is kept with its receiver type when
// it is exported (a user or an interface of the standard library may call it) or kept text names
// it. A const block is one unit, since dropping a spec would change iota.

// usedFeaturesDecl is the declaration of the features of the checked-in library, which the copy
// replaces with those of its parser.
const usedFeaturesDecl = "const usedFeatures = allFeatures\n"

// libUnit is a top-level declaration of the library.
type libUnit struct {
	file       int
	start, end int // byte range in the file, doc comment included
	names      []string
	recv       string // the receiver type of a method
	exported   bool   // a method with an exported name
	sig        string // the signature of a method
	isType     bool   // a type declaration
	surface    string // what a user of a type declaration sees: all but its unexported fields
	root       bool   // init, blank declarations
	text       string
	selects    []string // the identifiers that the declaration selects from (x in x.y), its packages among them
}

// libImportCut is an import of a library file: the name by which the file uses the package, and the bytes
// that dropping the import cuts.
type libImportCut struct {
	name       string
	start, end int
}

// pruneLib returns the files of the library for a parser with the features fs whose own files are
// roots, of which api are those that its users call (shakeLib).
//
// Everything up to the declarations that the parser's own text names depends on the library files and
// the features alone: the feature constant, the guarded statements that go, and the declarations of
// what is left. It is computed once for each library and feature set while it is in use (libAnalyses)
// and shared, since a run of the generator prunes the same library for each of many parsers, with the
// few feature sets they have. The shared analysis is read only: a pruning marks declarations in tables
// of its own and copies the text it keeps.
func pruneLib(files []libFile, fs common.FeatureSet, roots, api [][]byte) ([]libFile, error) {
	a, err := analysisOf(files, fs)
	if err != nil {
		return nil, err
	}
	return a.shake(roots, api), nil
}

// analysisKey identifies the library files and the feature set of a libAnalysis.
type analysisKey struct {
	files [sha256.Size]byte
	fs    common.FeatureSet
}

// libAnalysesMax is the most analyses libAnalyses keeps. An analysis holds the parsed library (about
// 2 MB of live heap) and takes some 30 ms to build, and a process may meet every one of the 4096 feature
// sets: the generators of a long-lived process (the playground, a language server) and the tests that
// check each feature set.
// The parsers that one run generates together have a few feature sets, and generations that run at
// once reuse one another's, which this bound keeps with room to spare.
const libAnalysesMax = 16

// libAnalyses holds the analyses of the libraries and feature sets that pruneLib met last, at most
// libAnalysesMax of them: the one used least recently goes first. A generation that still holds an
// analysis that has gone keeps it, since analyses are read only.
var libAnalyses struct {
	mu    sync.Mutex
	m     map[analysisKey]*list.Element // of order, whose values are *libAnalysisEntry
	order list.List                     // most recently used first
}

// libAnalysisEntry is an analysis in libAnalyses under its key.
type libAnalysisEntry struct {
	key analysisKey
	a   *libAnalysis
}

// analysisOf returns the analysis of the library files for the features fs. Concurrent calls for the
// same key may both build it; the first stored wins, and the two are equal.
func analysisOf(files []libFile, fs common.FeatureSet) (*libAnalysis, error) {
	h := sha256.New()
	for _, f := range files {
		fmt.Fprintf(h, "%d %s\n", len(f.data), f.name)
		h.Write(f.data)
	}
	key := analysisKey{fs: fs}
	h.Sum(key.files[:0])
	if a := cachedAnalysis(key, nil); a != nil {
		return a, nil
	}
	out, err := setFeatures(files, fs)
	if err != nil {
		return nil, err
	}
	a, err := analyzeLib(out)
	if err != nil {
		return nil, err
	}
	return cachedAnalysis(key, a), nil
}

// cachedAnalysis returns the analysis under key in libAnalyses and marks it used, or nil when there is
// none. With a non-nil a, it stores a under key when there is none, dropping the least recently used
// analysis beyond libAnalysesMax, and returns what is stored.
func cachedAnalysis(key analysisKey, a *libAnalysis) *libAnalysis {
	c := &libAnalyses
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.m[key]; ok {
		c.order.MoveToFront(e)
		return e.Value.(*libAnalysisEntry).a
	}
	if a == nil {
		return nil
	}
	if c.m == nil {
		c.m = map[analysisKey]*list.Element{}
	}
	c.m[key] = c.order.PushFront(&libAnalysisEntry{key: key, a: a})
	for c.order.Len() > libAnalysesMax {
		last := c.order.Back()
		c.order.Remove(last)
		delete(c.m, last.Value.(*libAnalysisEntry).key)
	}
	return a
}

// setFeatures returns the files with the features of the parser: usedFeatures set to fs, and the
// statements guarded by a feature that fs lacks dropped.
func setFeatures(files []libFile, fs common.FeatureSet) ([]libFile, error) {
	out := make([]libFile, len(files))
	copy(out, files)
	found := false
	for i, f := range out {
		if f.name != "features.go" {
			continue
		}
		if !bytes.Contains(f.data, []byte(usedFeaturesDecl)) {
			return nil, fmt.Errorf("the library file features.go lacks %q", strings.TrimSpace(usedFeaturesDecl))
		}
		decl := fmt.Sprintf("const usedFeatures feature = %d // %s\n", uint32(fs), fs)
		out[i].data = bytes.Replace(f.data, []byte(usedFeaturesDecl), []byte(decl), 1)
		found = true
	}
	if !found {
		return nil, fmt.Errorf("the library source has no features.go")
	}
	for i := range out {
		data, err := dropGuarded(out[i], fs)
		if err != nil {
			return nil, err
		}
		out[i].data = data
	}
	return out, nil
}

// featureBits maps the names of the library's feature constants to their bits.
func featureBits() map[string]common.Feature {
	m := map[string]common.Feature{}
	for i, n := range common.FeatureNames() {
		m["feature"+strings.ToUpper(n[:1])+n[1:]] = common.Feature(1) << i
	}
	return m
}

// dropGuarded returns the file without the statements whose guard is false for fs.
func dropGuarded(f libFile, fs common.FeatureSet) ([]byte, error) {
	if !bytes.Contains(f.data, []byte("usedFeatures&")) {
		return f.data, nil
	}
	fset := token.NewFileSet()
	file, err := goparser.ParseFile(fset, f.name, f.data, goparser.ParseComments|goparser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	bits := featureBits()
	type edit struct {
		start, end int
		text       string
	}
	var edits []edit
	var guardErr error
	off := func(p token.Pos) int { return fset.Position(p).Offset }
	// parentOf maps an if statement that is the else branch of another to that other.
	parentOf := map[*goast.IfStmt]*goast.IfStmt{}
	goast.Inspect(file, func(n goast.Node) bool {
		if s, ok := n.(*goast.IfStmt); ok {
			if e, ok := s.Else.(*goast.IfStmt); ok {
				parentOf[e] = s
			}
		}
		return true
	})
	goast.Inspect(file, func(n goast.Node) bool {
		s, ok := n.(*goast.IfStmt)
		if !ok {
			return true
		}
		on, isGuard, err := guardValue(s.Cond, bits, fs)
		if err != nil && guardErr == nil {
			guardErr = fmt.Errorf("%s: %w", fset.Position(s.Pos()), err)
		}
		if !isGuard || on {
			return true
		}
		if s.Init != nil && guardErr == nil {
			guardErr = fmt.Errorf("%s: a guard has an init statement", fset.Position(s.Pos()))
		}
		if s.Else != nil && bytes.Contains(f.data[off(s.Else.Pos()):off(s.Else.End())], []byte("usedFeatures")) && guardErr == nil {
			// The else replaces the statement as it is, so it must hold no guard of its own.
			guardErr = fmt.Errorf("%s: the else of a guard holds a guard", fset.Position(s.Pos()))
		}
		switch parent := parentOf[s]; {
		case s.Else != nil:
			edits = append(edits, edit{off(s.Pos()), off(s.End()), string(f.data[off(s.Else.Pos()):off(s.Else.End())])})
		case parent != nil:
			// The last branch of an if-else chain goes with its else.
			edits = append(edits, edit{off(parent.Body.End()), off(s.End()), ""})
		default:
			edits = append(edits, edit{off(s.Pos()), off(s.End()), ""})
		}
		return false
	})
	if guardErr != nil {
		return nil, guardErr
	}
	data := f.data
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		data = append(append(append([]byte(nil), data[:e.start]...), e.text...), data[e.end:]...)
	}
	return data, nil
}

// guardValue reports whether cond is a guard and, if so, whether it can be true for fs.
func guardValue(cond goast.Expr, bits map[string]common.Feature, fs common.FeatureSet) (on, isGuard bool, err error) {
	on = true
	for _, c := range conjuncts(cond) {
		f, ok, err := featureTest(c, bits)
		if err != nil {
			return false, false, err
		}
		if ok {
			isGuard = true
			if !fs.Has(f) {
				on = false
			}
		}
	}
	return on, isGuard, nil
}

func conjuncts(e goast.Expr) []goast.Expr {
	if p, ok := e.(*goast.ParenExpr); ok {
		return conjuncts(p.X)
	}
	if b, ok := e.(*goast.BinaryExpr); ok && b.Op == token.LAND {
		return append(conjuncts(b.X), conjuncts(b.Y)...)
	}
	return []goast.Expr{e}
}

// featureTest reports whether e is usedFeatures&featureX != 0, and X. Any other use of
// usedFeatures in a condition is an error, so that a guard the copy cannot read does not pass
// unnoticed.
func featureTest(e goast.Expr, bits map[string]common.Feature) (common.Feature, bool, error) {
	if !mentions(e, "usedFeatures") {
		return 0, false, nil
	}
	b, ok := e.(*goast.BinaryExpr)
	if ok && b.Op == token.NEQ {
		if and, ok := b.X.(*goast.BinaryExpr); ok && and.Op == token.AND {
			x, xok := and.X.(*goast.Ident)
			y, yok := and.Y.(*goast.Ident)
			z, zok := b.Y.(*goast.BasicLit)
			if xok && yok && zok && x.Name == "usedFeatures" && z.Value == "0" {
				if f, ok := bits[y.Name]; ok {
					return f, true, nil
				}
			}
		}
	}
	return 0, false, fmt.Errorf("a condition uses usedFeatures other than as a conjunct usedFeatures&featureX != 0")
}

func mentions(e goast.Expr, name string) bool {
	found := false
	goast.Inspect(e, func(n goast.Node) bool {
		if id, ok := n.(*goast.Ident); ok && id.Name == name {
			found = true
		}
		return !found
	})
	return found
}

// identifiers returns the identifiers of src as the Go scanner reads them.
func identifiers(src []byte, add func(string)) {
	var s scanner.Scanner
	fset := token.NewFileSet()
	s.Init(fset.AddFile("", -1, len(src)), src, nil, 0)
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			return
		}
		if tok == token.IDENT {
			add(lit)
		}
	}
}

// libAnalysis is the declarations of library files, which a pruning reads and never changes: the
// files, their top-level units and imports, and the tables of units by name, by receiver and by
// method name.
type libAnalysis struct {
	files        []libFile
	units        []*libUnit
	imports      [][]libImportCut // by file; the blank and dot imports, which a pruning keeps, are left out
	byName       map[string][]*libUnit
	isType       map[string]bool
	methods      map[string][]*libUnit // by receiver type
	methodsNamed map[string][]*libUnit // by method name
}

// shakeLib drops the top-level declarations of files that nothing kept names, then the imports
// that the rest no longer uses, and the files left without declarations; the files it returns are
// gofmt-formatted. roots are the files of the
// parser, api the parts of them that its users call (api.go, types.go and the userSurface of
// parser.go): the exported methods of a library type that api names, or that the declaration or the
// exported methods of such a type name, are kept, since a user can call them without naming them in
// the parser.
func shakeLib(files []libFile, roots, api [][]byte) ([]libFile, error) {
	a, err := analyzeLib(files)
	if err != nil {
		return nil, err
	}
	return a.shake(roots, api), nil
}

// analyzeLib formats the files with gofmt and parses them into the units of their top-level
// declarations. A pruning of the formatted files cuts whole declarations and import lines, and so
// writes formatted files without formatting them again (libAnalysis.write).
func analyzeLib(files []libFile) (*libAnalysis, error) {
	formatted := make([]libFile, len(files))
	for i, f := range files {
		data, err := format.Source(f.data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.name, err)
		}
		formatted[i] = libFile{f.name, data}
	}
	return parseLibUnits(formatted)
}

// parseLibUnits parses the files, as they are, into the units of their top-level declarations and their
// imports.
func parseLibUnits(files []libFile) (*libAnalysis, error) {
	fset := token.NewFileSet()
	var units []*libUnit
	imports := make([][]libImportCut, len(files))
	for i, f := range files {
		file, err := goparser.ParseFile(fset, f.name, f.data, goparser.ParseComments|goparser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		off := func(p token.Pos) int { return fset.Position(p).Offset }
		imports[i] = fileImports(fset, file, f.data)
		for _, d := range file.Decls {
			u := &libUnit{file: i}
			start := d.Pos()
			switch d := d.(type) {
			case *goast.FuncDecl:
				if d.Doc != nil {
					start = d.Doc.Pos()
				}
				u.names = []string{d.Name.Name}
				if d.Recv != nil {
					u.recv = recvName(d.Recv.List[0].Type)
					u.exported = d.Name.IsExported()
					u.sig = string(f.data[off(d.Type.Pos()):off(d.Type.End())])
				} else if d.Name.Name == "init" {
					u.root = true
				}
			case *goast.GenDecl:
				if d.Tok == token.IMPORT {
					continue
				}
				if d.Doc != nil {
					start = d.Doc.Pos()
				}
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *goast.TypeSpec:
						u.names = append(u.names, s.Name.Name)
						u.isType = true
						u.surface += typeSurface(f.data, off, s)
					case *goast.ValueSpec:
						for _, n := range s.Names {
							u.names = append(u.names, n.Name)
						}
					}
				}
				if slices.Contains(u.names, "_") {
					u.root = true
				}
			}
			u.start, u.end = off(start), off(d.End())
			u.text = string(f.data[u.start:u.end])
			u.selects = selected(d)
			units = append(units, u)
		}
	}
	byName := map[string][]*libUnit{}
	isType := map[string]bool{}
	methods := map[string][]*libUnit{}      // by receiver type
	methodsNamed := map[string][]*libUnit{} // by method name
	for _, u := range units {
		if u.recv != "" {
			methods[u.recv] = append(methods[u.recv], u)
			methodsNamed[u.names[0]] = append(methodsNamed[u.names[0]], u)
			continue
		}
		for _, n := range u.names {
			byName[n] = append(byName[n], u)
			isType[n] = isType[n] || u.isType
		}
	}
	return &libAnalysis{files: files, units: units, imports: imports, byName: byName, isType: isType, methods: methods, methodsNamed: methodsNamed}, nil
}

// shake keeps what the roots name, and what the units that are kept name in turn, and writes the
// files without the other declarations. It does not change the analysis.
func (a *libAnalysis) shake(roots, api [][]byte) []libFile {
	return a.write(a.keep(roots, api))
}

// keep returns the units that the roots name, and those that the units it keeps name in turn.
func (a *libAnalysis) keep(roots, api [][]byte) map[*libUnit]bool {
	units, byName, isType, methods, methodsNamed := a.units, a.byName, a.isType, a.methods, a.methodsNamed
	kept := map[*libUnit]bool{}
	keptType := map[string]bool{}
	user := map[string]bool{}
	named := map[string]bool{}
	var queue []*libUnit
	keep := func(u *libUnit) {
		if !kept[u] {
			kept[u] = true
			queue = append(queue, u)
		}
	}
	// keepMethods keeps the methods of the kept type t that a caller can reach.
	keepMethods := func(t string) {
		for _, m := range methods[t] {
			n := m.names[0]
			if named[n] || m.exported && (user[t] || implicitMethods[n]) {
				keep(m)
			}
		}
	}
	var markUser func(string)
	markUser = func(t string) {
		if !isType[t] || user[t] || !goast.IsExported(t) {
			return
		}
		user[t] = true
		if keptType[t] {
			for _, u := range byName[t] {
				identifiers([]byte(u.surface), markUser)
			}
			keepMethods(t)
		}
	}
	name := func(n string) {
		if named[n] {
			return
		}
		named[n] = true
		for _, u := range byName[n] {
			keep(u)
		}
		for _, m := range methodsNamed[n] {
			if keptType[m.recv] {
				keep(m)
			}
		}
	}
	for _, r := range roots {
		identifiers(r, name)
	}
	for _, r := range api {
		identifiers(r, markUser)
	}
	for _, u := range units {
		if u.root {
			keep(u)
		}
	}
	for len(queue) > 0 {
		u := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		identifiers([]byte(u.text), name)
		switch {
		case u.recv != "":
			if u.exported && user[u.recv] {
				identifiers([]byte(u.sig), markUser)
			}
		case u.isType:
			for _, t := range u.names {
				keptType[t] = true
				if user[t] {
					identifiers([]byte(u.surface), markUser)
				}
				keepMethods(t)
			}
		}
	}
	return kept
}

// write returns the files of the analysis with only the kept units and the imports that they select
// from, and without the files left with no unit. The files of the analysis are formatted
// (analyzeLib), and write cuts whole declarations and whole import lines (fileImports) and joins the
// text on the two sides of each cut as gofmt does: at most one blank line between two declarations or
// two import groups, none at the start or the end of an import block, and none at the end of the file.
// So the files it returns are formatted as well, which TestShakeMatchesFormat checks against
// formatting them.
func (a *libAnalysis) write(kept map[*libUnit]bool) []libFile {
	out := make([]libFile, 0, len(a.files))
	for i, f := range a.files {
		used := map[string]bool{}
		var cuts []libCut
		any := false
		for _, u := range a.units {
			if u.file != i {
				continue
			}
			if !kept[u] {
				cuts = append(cuts, libCut{u.start, u.end, false})
				continue
			}
			any = true
			for _, n := range u.selects {
				used[n] = true
			}
		}
		if !any {
			continue
		}
		for _, im := range a.imports[i] {
			if !used[im.name] {
				cuts = append(cuts, libCut{im.start, im.end, true})
			}
		}
		slices.SortFunc(cuts, func(x, y libCut) int { return x.start - y.start })
		out = append(out, libFile{f.name, joinCuts(f.data, cuts)})
	}
	return out
}

// libCut is a range of a formatted library file that a pruning drops: a declaration, or an import.
type libCut struct {
	start, end int
	imp        bool
}

// joinCuts returns src without the cuts, which are sorted and do not overlap, joining the text on the
// two sides of each cut as gofmt would.
func joinCuts(src []byte, cuts []libCut) []byte {
	if len(cuts) == 0 {
		return src
	}
	b := append([]byte(nil), src[:cuts[0].start]...)
	for k, c := range cuts {
		next := len(src)
		if k+1 < len(cuts) {
			next = cuts[k+1].start
		}
		seg := src[c.end:next]
		if c.imp {
			// The cut is the whole lines of an import (fileImports). An emptied block is "import ()",
			// and no blank line opens or closes a block.
			if bytes.HasSuffix(b, []byte("(\n")) {
				seg = bytes.TrimLeft(seg, "\n")
				if bytes.HasPrefix(seg, []byte(")")) {
					b = b[:len(b)-1]
				}
			} else if bytes.HasPrefix(seg, []byte(")")) && bytes.HasSuffix(b, []byte("\n\n")) {
				b = b[:len(b)-1]
			}
		}
		// At most one blank line: two newlines in a row where the cut joins the text.
		trailing := len(b) - len(bytes.TrimRight(b, "\n"))
		leading := len(seg) - len(bytes.TrimLeft(seg, "\n"))
		if excess := trailing + leading - 2; excess > 0 && trailing > 0 {
			drop := min(excess, leading)
			seg = seg[drop:]
			b = b[:len(b)-(excess-drop)]
		}
		b = append(b, seg...)
	}
	if trimmed := bytes.TrimRight(b, "\n"); len(trimmed) < len(b)-1 {
		b = b[:len(trimmed)+1]
	}
	return b
}

// selected returns the identifiers that the declaration selects from, as x in x.y, once each.
func selected(d goast.Decl) []string {
	var out []string
	seen := map[string]bool{}
	goast.Inspect(d, func(n goast.Node) bool {
		if s, ok := n.(*goast.SelectorExpr); ok {
			if id, ok := s.X.(*goast.Ident); ok && !seen[id.Name] {
				seen[id.Name] = true
				out = append(out, id.Name)
			}
		}
		return true
	})
	return out
}

// libRoots returns the roots and the api of a pruning of the library (shakeLib) for the parser's own
// files: every file is a root, and the api is the files but parser.go, of which it is the userSurface.
func libRoots(files []common.GeneratedFile) (roots, api [][]byte, err error) {
	for _, f := range files {
		roots = append(roots, f.Content)
		if f.Path != "parser.go" {
			api = append(api, f.Content)
			continue
		}
		surface, err := userSurface(f.Content)
		if err != nil {
			return nil, nil, err
		}
		api = append(api, surface)
	}
	return roots, api, nil
}

// userSurface returns the parts of src, a generated Go file of the parser's package, that a user of
// the package reaches without naming the library: the signatures of its exported functions and of
// the exported methods of its exported types, the surfaces of its exported types (typeSurface), and
// the declarations of its exported constants and variables. A type of the parser that embeds a
// library type, such as the typed Document, thus makes the exported methods of that type user API.
func userSurface(src []byte) ([]byte, error) {
	fset := token.NewFileSet()
	file, err := goparser.ParseFile(fset, "parser.go", src, goparser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	off := func(p token.Pos) int { return fset.Position(p).Offset }
	var b bytes.Buffer
	for _, d := range file.Decls {
		switch d := d.(type) {
		case *goast.FuncDecl:
			if !d.Name.IsExported() || d.Recv != nil && !goast.IsExported(recvName(d.Recv.List[0].Type)) {
				continue
			}
			b.Write(src[off(d.Type.Pos()):off(d.Type.End())])
			b.WriteByte('\n')
		case *goast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *goast.TypeSpec:
					if s.Name.IsExported() {
						b.WriteString(typeSurface(src, off, s))
						b.WriteByte('\n')
					}
				case *goast.ValueSpec:
					if slices.ContainsFunc(s.Names, (*goast.Ident).IsExported) {
						b.Write(src[off(s.Pos()):off(s.End())])
						b.WriteByte('\n')
					}
				}
			}
		}
	}
	return b.Bytes(), nil
}

// typeSurface returns the text of the type of s that a user of the type can reach: all of it but
// the unexported fields of a struct.
func typeSurface(src []byte, off func(token.Pos) int, s *goast.TypeSpec) string {
	st, ok := s.Type.(*goast.StructType)
	if !ok {
		return string(src[off(s.Type.Pos()):off(s.Type.End())])
	}
	var b strings.Builder
	for _, f := range st.Fields.List {
		exported := len(f.Names) == 0 // an embedded field
		for _, n := range f.Names {
			exported = exported || n.IsExported()
		}
		if exported {
			b.Write(src[off(f.Type.Pos()):off(f.Type.End())])
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// implicitMethods are the names of the methods that code outside the library can call through an
// interface without naming them in the library or the parser: those of the interfaces of the
// standard library that the library's types satisfy, and those of the interfaces and type constraints
// of package core and value/impl (TestImplicitMethodsCoverCore).
var implicitMethods = map[string]bool{
	"Error": true, "String": true, "GoString": true, "Format": true, "Unwrap": true, "Is": true, "As": true,
	"MarshalJSON": true, "UnmarshalJSON": true, "MarshalText": true, "UnmarshalText": true,
	"Len": true, "Less": true, "Swap": true, "Push": true, "Pop": true, "Read": true, "Write": true, "Close": true,
	"LineCol": true, "Text": true, "Failure": true, "Recovered": true, "NewSide": true,
	"Summarize": true, "SummarizeAll": true, "Shifted": true,
}

func recvName(e goast.Expr) string {
	switch e := e.(type) {
	case *goast.StarExpr:
		return recvName(e.X)
	case *goast.IndexExpr:
		return recvName(e.X)
	case *goast.IndexListExpr:
		return recvName(e.X)
	case *goast.Ident:
		return e.Name
	}
	return ""
}

// importNames are the package names of the imports of the library whose last path element is not
// their name.
var importNames = map[string]string{
	"math/rand/v2": "rand",
	"syntaxir.dev/sxir/pkg/runtime/value/impl": "valueimpl",
}

// fileImports returns the imports of the file that a pruning may drop, with the bytes that dropping
// each cuts: whole lines, with a comment that ends the line, since a cut that leaves the indentation
// or the comment behind leaves a blank or a stray line, which splits the import group; and the whole
// declaration of an import without parentheses. Blank and dot imports are left out.
func fileImports(fset *token.FileSet, file *goast.File, src []byte) []libImportCut {
	single := map[*goast.ImportSpec]*goast.GenDecl{}
	for _, d := range file.Decls {
		if g, ok := d.(*goast.GenDecl); ok && g.Tok == token.IMPORT && !g.Lparen.IsValid() {
			single[g.Specs[0].(*goast.ImportSpec)] = g
		}
	}
	var out []libImportCut
	for _, im := range file.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		n := path.Base(p)
		if alt, ok := importNames[p]; ok {
			n = alt
		}
		if im.Name != nil {
			if im.Name.Name == "_" || im.Name.Name == "." {
				continue
			}
			n = im.Name.Name
		}
		var node goast.Node = im
		if g, ok := single[im]; ok {
			node = g
		}
		start, end := fset.Position(node.Pos()).Offset, fset.Position(node.End()).Offset
		if ls := bytes.LastIndexByte(src[:start], '\n') + 1; len(bytes.TrimSpace(src[ls:start])) == 0 {
			start = ls
			le := len(src)
			if i := bytes.IndexByte(src[end:], '\n'); i >= 0 {
				le = end + i
			}
			if rest := bytes.TrimSpace(src[end:le]); len(rest) == 0 || bytes.HasPrefix(rest, []byte("//")) {
				end = min(le+1, len(src))
			}
		}
		out = append(out, libImportCut{n, start, end})
	}
	return out
}
