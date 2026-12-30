package print

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"slices"
	"strconv"
	"strings"
)

// RowSharing is the parameter of the Go printer that shares the rows of the derived tables (shareRows):
// a row of a table of the insertion or the strict program whose code is that of the row of the
// program's table at its position is that row, and its code is not printed again. Each row that is
// shared is one site (Params.Decide), a sharedRow.
const RowSharing = "row-sharing"

// sharedRow is a site of RowSharing: the row Row of the derived table Table.
type sharedRow struct {
	Table string
	Row   int
}

// SiteLabel names the site by its row.
func (s sharedRow) SiteLabel() string { return fmt.Sprintf("%s[%d]", s.Table, s.Row) }

// The tables of the insertion and the strict program have the rules of the grammar, in the order of the
// program, and then the value-free twins that their rules call (SetInsertion, SetStrict). They differ
// from the program's tables only in the rules whose flags or code their own compilation changes, in the
// rules that reach those, and in the twins. shareRows
// finds the rows that do not differ and makes each the row of the program's table at its position, so
// that the parser prints the code of a rule once for all the tables in which it is the same.
//
// The comparison is of the printed code, the source of what a row runs. A unit is a package-level
// function, variable or constant; a row is a row of a rule table: the row's data (its element in the
// spec, string and extra tables of NewRules), the statements of the init functions that set its
// fields, and for a typed table (NewTRules) or a traced copy (TraceRules, TraceTRules) the row of the
// table it derives from. A rule row's position is part of it: it is the rule's ID, which keys the
// memo entries of the rule. Two items are equal when their texts are equal with every local identifier
// renamed in order of appearance and every reference to a unit or a row replaced by the class of what
// it names: the greatest such equivalence, found by refining one class of every item until the classes
// are stable. Equal rows run the same code on the rows of equal classes, so a row equal to the
// program's row at its position can be that row. A variable that a statement assigns, or whose method a
// statement calls, has state of its own: references to it compare by name.
//
// Sharing changes what a row of a derived table is in three ways, each of which keeps what a parse
// does. The row's grammar (Rule.g) is the program's: only the entry of a parse reads it, for the
// options, the seen-memo stride and the run sites of the parse (setGrammar), so a row that a parse
// enters is shared only when the grammars have the same of those. The row's leader numbers are the
// program's (numberLeaders): the leaders of its cycle are rows that it reaches, which are equal. And
// its traced copy is the program row's (TraceRules keeps one copy of a rule), so a row is shared only
// when its traced copy is equal too.
//
// decide is asked about each row of a derived table, with whether it is equal to the program's row at
// its position; the row is shared when it returns true.
//
// positionless leaves the position of a rule row out of what the row is, so that the rows of a rule at
// different positions are equal: a test's mutant (Hooks.ShareRowsPositionless).
func shareRows(src []byte, decideRow func(table string, row int, equal bool) bool, decideUnit func(name string) bool, positionless bool) ([]byte, error) {
	s, err := newRowSharing(src, positionless)
	if err != nil {
		return nil, err
	}
	if len(s.links) == 0 {
		return src, nil
	}
	s.refine()
	return s.rewrite(decideRow, decideUnit)
}

// partKind is the kind of a part of the template of an item.
type partKind uint8

const (
	partText partKind = iota // text
	partUnit                 // a reference to a unit
	partRow                  // a reference to a row
)

// part is a part of a template: text, or a reference whose text is the class of what it names.
type part struct {
	kind  partKind
	text  string
	unit  int
	table *rowTable
	row   int
}

// template is the text of an item with its references to units and rows left open.
type template []part

// unit is a package-level function, variable or constant.
type unit struct {
	name     string
	decl     ast.Decl       // the declaration, a FuncDecl or the GenDecl of spec
	spec     *ast.ValueSpec // the spec of a variable or constant, nil for a function
	stateful bool
	tmpl     template
	refs     []int // the units it names
	class    int
}

// rowTable is a rule table that the init functions build.
type rowTable struct {
	name string
	// kind is how the table is made: by NewRules from its spec, string and extra tables, by
	// NewTRules from the table base, or as the traced copy of base (TraceRules, TraceTRules).
	kind               tableKind
	base               *rowTable
	spec, strs, extras *ast.CompositeLit
	n                  int
	grammar            string // the grammar whose rules it is (SetRules), for a NewRules table
	nseen              string
	main               *rowTable    // the table whose rows its rows may be (SetInsertion, SetStrict, ...)
	link               ast.Stmt     // the statement that links it to main
	made               ast.Stmt     // the statement that makes it
	traced             *rowTable    // its traced copy
	stmts              [][]ast.Stmt // the statements that set the fields of each row
	tmpl               []template
	class              []int
	unsupported        string // why the rows of the table are not shared, if they are not
}

type tableKind uint8

const (
	tableRules tableKind = iota
	tableTyped
	tableTraced
)

// rowSharing is the analysis of shareRows over one source file.
type rowSharing struct {
	src    []byte
	fset   *token.FileSet
	file   *ast.File
	units  []*unit
	unitOf map[any]int // the unit of a declaration: a FuncDecl or a ValueSpec
	tables map[string]*rowTable
	order  []*rowTable
	links  []*rowTable // the tables linked to a main table, in the order of their links
	// stmts are the top-level statements of the init functions and of the functions that they call
	// without arguments, in order: the statements that build the tables.
	stmts      []ast.Stmt
	containers map[*ast.FuncDecl]bool
	// entries are the rows that a parse can enter, by position: those named outside the code of the
	// rows and the start rules.
	entries map[int]bool
	// facts are the facts of each grammar that the entry of a parse reads: its seen count and its run
	// keys.
	facts map[string]string
	// starts are the names of the start rules.
	starts []string
	// positionless leaves the positions out of the rule rows (shareRows).
	positionless bool
}

func newRowSharing(src []byte, positionless bool) (*rowSharing, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "parser.go", src, parser.ParseComments)
	if err != nil {
		return nil, fmt.Errorf("internal error: row sharing: %w", err)
	}
	s := &rowSharing{src: src, fset: fset, file: file, unitOf: map[any]int{}, tables: map[string]*rowTable{},
		containers: map[*ast.FuncDecl]bool{}, entries: map[int]bool{}, facts: map[string]string{}, positionless: positionless}
	s.collectUnits()
	if err := s.collectTables(); err != nil {
		return nil, err
	}
	s.markStateful()
	for _, u := range s.units {
		u.tmpl, u.refs = s.template(u.node(), u.nameIdent())
		if u.spec != nil {
			// A constant is not a variable with the same value.
			u.tmpl = append(template{{text: u.decl.(*ast.GenDecl).Tok.String() + " "}}, u.tmpl...)
		}
	}
	for _, t := range s.order {
		t.tmpl = make([]template, t.n)
		t.class = make([]int, t.n)
		for i := range t.n {
			t.tmpl[i] = s.rowTemplate(t, i)
		}
	}
	s.findEntries()
	return s, nil
}

func (u *unit) node() ast.Node {
	if u.spec != nil {
		return u.spec
	}
	return u.decl
}

func (u *unit) nameIdent() *ast.Ident {
	if u.spec != nil {
		return u.spec.Names[0]
	}
	return u.decl.(*ast.FuncDecl).Name
}

// collectUnits finds the units and the functions that build the tables: the init functions and the
// functions that they call without arguments.
func (s *rowSharing) collectUnits() {
	for _, d := range s.file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv != nil || d.Name.Name == "init" || d.Name.Name == "_" {
				continue
			}
			s.unitOf[d] = len(s.units)
			s.units = append(s.units, &unit{name: d.Name.Name, decl: d})
		case *ast.GenDecl:
			if d.Tok != token.VAR && d.Tok != token.CONST {
				continue
			}
			for _, sp := range d.Specs {
				v := sp.(*ast.ValueSpec)
				if len(v.Names) != 1 || v.Names[0].Name == "_" {
					continue
				}
				s.unitOf[v] = len(s.units)
				s.units = append(s.units, &unit{name: v.Names[0].Name, decl: d, spec: v})
			}
		}
	}
	funcs := map[string]*ast.FuncDecl{}
	for _, d := range s.file.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Recv == nil {
			funcs[f.Name.Name] = f
		}
	}
	var add func(f *ast.FuncDecl)
	add = func(f *ast.FuncDecl) {
		if s.containers[f] || f.Body == nil {
			return
		}
		s.containers[f] = true
		for _, st := range f.Body.List {
			s.stmts = append(s.stmts, st)
			var call *ast.CallExpr
			switch st := st.(type) {
			case *ast.ExprStmt:
				call, _ = st.X.(*ast.CallExpr)
			case *ast.DeferStmt:
				call = st.Call
			}
			if call != nil && len(call.Args) == 0 {
				if id, ok := call.Fun.(*ast.Ident); ok && funcs[id.Name] != nil && id.Name != "init" {
					add(funcs[id.Name])
				}
			}
		}
	}
	for _, d := range s.file.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Recv == nil && f.Name.Name == "init" {
			add(f)
		}
	}
}

// callName returns the name of the function that call calls, without its package.
func callName(call *ast.CallExpr) string {
	switch f := call.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	case *ast.IndexExpr: // an instantiation
		return callName(&ast.CallExpr{Fun: f.X})
	case *ast.IndexListExpr:
		return callName(&ast.CallExpr{Fun: f.X})
	}
	return ""
}

// identName returns the name of e if it is an identifier, or "".
func identName(e ast.Expr) string {
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	if sl, ok := e.(*ast.SliceExpr); ok && sl.Low == nil && sl.High == nil {
		return identName(sl.X)
	}
	return ""
}

// rowOf returns the table and the row of the expression T[i], or nil.
func (s *rowSharing) rowOf(e ast.Expr) (*rowTable, int) {
	ix, ok := e.(*ast.IndexExpr)
	if !ok {
		return nil, 0
	}
	t := s.tables[identName(ix.X)]
	lit, ok := ix.Index.(*ast.BasicLit)
	if t == nil || !ok || lit.Kind != token.INT {
		return nil, 0
	}
	i, err := strconv.Atoi(lit.Value)
	if err != nil || i < 0 || i >= t.n {
		return nil, 0
	}
	return t, i
}

// rowRoot returns the row whose field the left side of an assignment sets: T[i] under selectors.
func (s *rowSharing) rowRoot(e ast.Expr) (*rowTable, int) {
	for {
		sel, ok := e.(*ast.SelectorExpr)
		if !ok {
			break
		}
		e = sel.X
	}
	return s.rowOf(e)
}

// collectTables finds the tables, how each is made and linked, and the statements that set the fields
// of their rows.
func (s *rowSharing) collectTables() error {
	specs := map[string]*ast.CompositeLit{}
	for _, u := range s.units {
		if u.spec != nil && len(u.spec.Values) == 1 {
			if cl, ok := u.spec.Values[0].(*ast.CompositeLit); ok {
				specs[u.name] = cl
			}
		}
	}
	for _, st := range s.stmts {
		as, ok := st.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
			continue
		}
		name := identName(as.Lhs[0])
		call, ok := as.Rhs[0].(*ast.CallExpr)
		if name == "" || !ok {
			continue
		}
		t := &rowTable{name: name, made: st}
		switch callName(call) {
		case "NewRules":
			if len(call.Args) != 3 {
				continue
			}
			t.kind = tableRules
			t.spec, t.strs, t.extras = specs[identName(call.Args[0])], specs[identName(call.Args[1])], specs[identName(call.Args[2])]
			if t.spec == nil || t.strs == nil || t.extras == nil {
				return fmt.Errorf("internal error: row sharing: the tables of %s are not literals", name)
			}
			t.n = len(t.spec.Elts)
		case "NewTRules", "TraceRules", "TraceTRules":
			if len(call.Args) != 1 || s.tables[identName(call.Args[0])] == nil {
				continue
			}
			t.kind = tableTyped
			if callName(call) != "NewTRules" {
				t.kind = tableTraced
			}
			t.base = s.tables[identName(call.Args[0])]
			t.n = t.base.n
			if t.kind == tableTraced {
				t.base.traced = t
			}
		default:
			continue
		}
		if s.tables[name] != nil {
			return fmt.Errorf("internal error: row sharing: the table %s is made twice", name)
		}
		t.stmts = make([][]ast.Stmt, t.n)
		s.tables[name] = t
		s.order = append(s.order, t)
	}
	for _, st := range s.stmts {
		switch st := st.(type) {
		case *ast.ExprStmt:
			call, ok := st.X.(*ast.CallExpr)
			if !ok {
				continue
			}
			switch callName(call) {
			case "SetRules":
				if t := s.tables[identName(call.Args[0])]; t != nil && len(call.Args) == 2 {
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok {
						return fmt.Errorf("internal error: row sharing: SetRules of %s has no grammar", t.name)
					}
					t.grammar, t.nseen = identName(sel.X), s.text(call.Args[1])
				}
			case "SetInsertion", "SetStrict", "SetTInsertion", "SetTStrict":
				if len(call.Args) != 2 {
					continue
				}
				m, t := s.tables[identName(call.Args[0])], s.tables[identName(call.Args[1])]
				if m == nil || t == nil {
					continue
				}
				if t.main != nil {
					return fmt.Errorf("internal error: row sharing: the table %s is linked twice", t.name)
				}
				t.main, t.link = m, st
				s.links = append(s.links, t)
			}
		case *ast.AssignStmt:
			if len(st.Lhs) != 1 {
				continue
			}
			if t, i := s.rowRoot(st.Lhs[0]); t != nil {
				if _, whole := st.Lhs[0].(*ast.IndexExpr); whole {
					t.unsupported = "a statement replaces a row"
					continue
				}
				t.stmts[i] = append(t.stmts[i], st)
			}
		case *ast.RangeStmt:
			// for _, k := range GRunKeys { G.SetRunKey(k.site, k.vars, k.bind) }
			if len(st.Body.List) == 1 {
				if es, ok := st.Body.List[0].(*ast.ExprStmt); ok {
					if call, ok := es.X.(*ast.CallExpr); ok && callName(call) == "SetRunKey" {
						if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
							s.facts[identName(sel.X)] += "keys " + s.valueText(identName(st.X))
						}
					}
				}
			}
		}
	}
	for _, st := range s.stmts {
		if as, ok := st.(*ast.AssignStmt); ok && len(as.Lhs) == 1 && len(as.Rhs) == 1 {
			if cl, ok := as.Rhs[0].(*ast.CompositeLit); ok && identName(as.Lhs[0]) == "" {
				if sel, ok := as.Lhs[0].(*ast.SelectorExpr); ok && sel.Sel.Name == "Starts" {
					for _, e := range cl.Elts {
						if lit, ok := e.(*ast.BasicLit); ok {
							if v, err := strconv.Unquote(lit.Value); err == nil {
								s.starts = append(s.starts, v)
							}
						}
					}
				}
			}
		}
	}
	for _, t := range s.order {
		if t.kind == tableRules {
			s.facts[t.grammar] = "seen " + t.nseen + " " + s.facts[t.grammar]
		}
	}
	s.checkUses()
	return nil
}

// checkUses marks the tables that a statement of the init functions uses in a way that shareRows does
// not know: their rows are not shared. The known uses are the statements that make a table, link it,
// give it its grammar and set the fields of its rows.
func (s *rowSharing) checkUses() {
	known := map[ast.Stmt]bool{}
	for _, t := range s.order {
		known[t.made] = true
		if t.link != nil {
			known[t.link] = true
		}
		for _, l := range t.stmts {
			for _, st := range l {
				known[st] = true
			}
		}
	}
	for _, st := range s.stmts {
		if known[st] {
			continue
		}
		if es, ok := st.(*ast.ExprStmt); ok {
			if call, ok := es.X.(*ast.CallExpr); ok && callName(call) == "SetRules" {
				continue
			}
		}
		ast.Inspect(st, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				if t := s.tables[id.Name]; t != nil && id.Obj != nil && s.isUnitObj(id.Obj) {
					t.unsupported = "an init statement uses the table: " + s.text(st)
				}
			}
			return true
		})
	}
}

func (s *rowSharing) isUnitObj(o *ast.Object) bool {
	_, ok := s.unitOf[o.Decl]
	if !ok {
		if f, isFunc := o.Decl.(*ast.FuncDecl); isFunc {
			_, ok = s.unitOf[f]
		}
	}
	return ok
}

// unitOfObj returns the unit that the object names, or -1.
func (s *rowSharing) unitOfObj(o *ast.Object) int {
	if o == nil {
		return -1
	}
	if u, ok := s.unitOf[o.Decl]; ok {
		return u
	}
	return -1
}

// markStateful marks the variables that a statement assigns or whose method a statement calls.
func (s *rowSharing) markStateful() {
	root := func(e ast.Expr) *ast.Ident {
		for {
			switch x := e.(type) {
			case *ast.SelectorExpr:
				e = x.X
			case *ast.IndexExpr:
				e = x.X
			case *ast.StarExpr:
				e = x.X
			case *ast.ParenExpr:
				e = x.X
			case *ast.Ident:
				return x
			default:
				return nil
			}
		}
	}
	mark := func(id *ast.Ident) {
		if id == nil {
			return
		}
		if u := s.unitOfObj(id.Obj); u >= 0 && s.units[u].spec != nil {
			s.units[u].stateful = true
		}
	}
	ast.Inspect(s.file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for _, l := range n.Lhs {
				mark(root(l))
			}
		case *ast.IncDecStmt:
			mark(root(n.X))
		case *ast.CallExpr:
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok {
				mark(root(sel.X))
			}
		}
		return true
	})
	for _, u := range s.units {
		if u.spec != nil && len(u.spec.Values) == 0 {
			u.stateful = true // a variable without a value is set by the code
		}
	}
}

// text returns the source of the node.
func (s *rowSharing) text(n ast.Node) string {
	return string(s.src[s.fset.Position(n.Pos()).Offset:s.fset.Position(n.End()).Offset])
}

// valueText returns the source of the value of the package variable name.
func (s *rowSharing) valueText(name string) string {
	for _, u := range s.units {
		if u.name == name && u.spec != nil && len(u.spec.Values) == 1 {
			return s.text(u.spec.Values[0])
		}
	}
	return "?" + name
}

// template returns the template of the node, and the units that it names. self, if not nil, is the
// name of the declaration, which the template leaves out.
func (s *rowSharing) template(n ast.Node, self *ast.Ident) (template, []int) {
	type span struct {
		end int
		p   part
	}
	spans := map[int]span{}
	locals := map[*ast.Object]int{}
	var refs []int
	off := func(p token.Pos) int { return s.fset.Position(p).Offset }
	ast.Inspect(n, func(x ast.Node) bool {
		switch x := x.(type) {
		case *ast.IndexExpr:
			if t, i := s.rowOf(x); t != nil {
				spans[off(x.Pos())] = span{off(x.End()), part{kind: partRow, table: t, row: i}}
				return false
			}
		case *ast.Ident:
			if x == self {
				spans[off(x.Pos())] = span{off(x.End()), part{text: "_"}}
				return false
			}
			if x.Obj == nil {
				return false
			}
			if u := s.unitOfObj(x.Obj); u >= 0 {
				refs = append(refs, u)
				if s.units[u].stateful || s.tables[x.Name] != nil {
					return false // by name
				}
				spans[off(x.Pos())] = span{off(x.End()), part{kind: partUnit, unit: u}}
				return false
			}
			if s.file.Scope.Lookup(x.Name) == x.Obj {
				return false // a package-level name that is no unit, a type: by name
			}
			k, ok := locals[x.Obj]
			if !ok {
				k = len(locals)
				locals[x.Obj] = k
			}
			spans[off(x.Pos())] = span{off(x.End()), part{text: "L" + strconv.Itoa(k)}}
		}
		return true
	})
	start, end := off(n.Pos()), off(n.End())
	var sc scanner.Scanner
	file := token.NewFileSet().AddFile("", -1, end-start)
	sc.Init(file, s.src[start:end], nil, 0)
	var t template
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			t = append(t, part{text: b.String()})
			b.Reset()
		}
	}
	skipTo := -1
	for {
		pos, tok, lit := sc.Scan()
		if tok == token.EOF {
			break
		}
		o := start + file.Offset(pos)
		if o < skipTo {
			continue
		}
		if sp, ok := spans[o]; ok {
			if sp.p.kind == partText {
				b.WriteString(sp.p.text)
				b.WriteByte(' ')
			} else {
				flush()
				t = append(t, sp.p)
			}
			skipTo = sp.end
			continue
		}
		switch {
		case tok == token.SEMICOLON && lit == "\n":
			b.WriteString("; ")
		case lit != "":
			b.WriteString(lit)
			b.WriteByte(' ')
		default:
			b.WriteString(tok.String())
			b.WriteByte(' ')
		}
	}
	flush()
	return t, refs
}

// rowTemplate returns the template of the row i of the table t.
func (s *rowSharing) rowTemplate(t *rowTable, i int) template {
	var tm template
	add := func(n ast.Node) {
		x, _ := s.template(n, nil)
		tm = append(tm, x...)
	}
	switch t.kind {
	case tableRules:
		// The position of the row is its ID (NewRules), which the memo entries of the rule are
		// keyed by: rows at different positions differ, so a unit that names one is not a unit
		// that names the other.
		tm = append(tm, part{text: "spec "})
		if !s.positionless {
			tm = append(tm, part{text: strconv.Itoa(i) + " "})
		}
		e := t.spec.Elts[i]
		add(e)
		// The scope and the variables of the row index the string table.
		if cl, ok := e.(*ast.CompositeLit); ok && len(cl.Elts) == 6 {
			for _, f := range cl.Elts[4:] {
				lit, ok := f.(*ast.BasicLit)
				k, err := strconv.Atoi(lit.Value)
				if !ok || err != nil || k >= len(t.strs.Elts) {
					t.unsupported = "a row of the spec table is not positional"
					break
				}
				tm = append(tm, part{text: " strs "})
				add(t.strs.Elts[k])
			}
		} else {
			t.unsupported = "a row of the spec table is not positional"
		}
		for _, x := range t.extras.Elts {
			if cl, ok := x.(*ast.CompositeLit); ok && len(cl.Elts) > 0 {
				if lit, ok := cl.Elts[0].(*ast.BasicLit); ok && lit.Value == strconv.Itoa(i) {
					tm = append(tm, part{text: " extra "})
					add(x)
				}
			}
		}
	case tableTyped:
		tm = append(tm, part{text: "typed "}, part{kind: partRow, table: t.base, row: i})
	case tableTraced:
		tm = append(tm, part{text: "traced "}, part{kind: partRow, table: t.base, row: i})
	}
	for _, st := range t.stmts[i] {
		tm = append(tm, part{text: " set "})
		add(st)
	}
	if t.traced != nil {
		// An observed parse runs the traced copy of the row, which is part of what the row is.
		tm = append(tm, part{text: " traced copy "}, part{kind: partRow, table: t.traced, row: i})
	}
	return tm
}

// findEntries finds the rows that a parse can enter: the rows that code other than that of the rows
// names, and the start rules.
func (s *rowSharing) findEntries() {
	// The code of the rows: the units that their templates reach.
	body := make([]bool, len(s.units))
	var stack []int
	visit := func(u int) {
		if !body[u] {
			body[u] = true
			stack = append(stack, u)
		}
	}
	for _, t := range s.order {
		for _, tm := range t.tmpl {
			for _, p := range tm {
				if p.kind == partUnit {
					visit(p.unit)
				}
			}
		}
		for _, l := range t.stmts {
			for _, st := range l {
				_, refs := s.template(st, nil)
				for _, u := range refs {
					visit(u)
				}
			}
		}
	}
	for len(stack) > 0 {
		u := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, r := range s.units[u].refs {
			visit(r)
		}
	}
	inRows := map[ast.Stmt]bool{}
	for _, t := range s.order {
		for _, l := range t.stmts {
			for _, st := range l {
				inRows[st] = true
			}
		}
	}
	entry := func(n ast.Node) {
		ast.Inspect(n, func(x ast.Node) bool {
			if e, ok := x.(ast.Expr); ok {
				if t, i := s.rowOf(e); t != nil {
					s.entries[i] = true
					return false
				}
			}
			return true
		})
	}
	for _, d := range s.file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if s.containers[d] {
				for _, st := range d.Body.List {
					if !inRows[st] {
						entry(st)
					}
				}
				continue
			}
			if u, ok := s.unitOf[d]; ok && body[u] {
				continue
			}
			entry(d)
		case *ast.GenDecl:
			for _, sp := range d.Specs {
				if u, ok := s.unitOf[sp]; ok && body[u] {
					continue
				}
				entry(sp)
			}
		}
	}
	for _, t := range s.order {
		if t.kind != tableRules {
			continue
		}
		for i, e := range t.spec.Elts {
			if cl, ok := e.(*ast.CompositeLit); ok && len(cl.Elts) > 0 {
				if lit, ok := cl.Elts[0].(*ast.BasicLit); ok {
					if name, err := strconv.Unquote(lit.Value); err == nil && slices.Contains(s.starts, name) {
						s.entries[i] = true
					}
				}
			}
		}
	}
}

// refine finds the classes of the units and the rows: it starts from one class and splits the classes
// by the texts of their items until they are stable.
func (s *rowSharing) refine() {
	render := func(b *strings.Builder, prev int, tm template) {
		b.Reset()
		b.WriteString(strconv.Itoa(prev))
		b.WriteByte('|')
		for _, p := range tm {
			switch p.kind {
			case partText:
				b.WriteString(p.text)
			case partUnit:
				fmt.Fprintf(b, "#u%d ", s.units[p.unit].class)
			case partRow:
				fmt.Fprintf(b, "#r%d ", p.table.class[p.row])
			}
		}
	}
	n := 1
	var b strings.Builder
	for {
		ids := map[string]int{}
		unitClass := make([]int, len(s.units))
		rowClass := make([][]int, len(s.order))
		for i, u := range s.units {
			render(&b, u.class, u.tmpl)
			unitClass[i] = classID(ids, "u"+b.String())
		}
		for k, t := range s.order {
			rowClass[k] = make([]int, t.n)
			for i := range t.n {
				render(&b, t.class[i], t.tmpl[i])
				rowClass[k][i] = classID(ids, "r"+b.String())
			}
		}
		for i, u := range s.units {
			u.class = unitClass[i]
		}
		for k, t := range s.order {
			t.class = rowClass[k]
		}
		if len(ids) == n {
			return
		}
		n = len(ids)
	}
}

func classID(ids map[string]int, sig string) int {
	if id, ok := ids[sig]; ok {
		return id
	}
	id := len(ids)
	ids[sig] = id
	return id
}

// equalRow reports whether the row i of the linked table t can be the row of its main table: the rows are
// equal, so are their traced copies, the row of a typed table derives from a row that is shared, and a
// row that a parse can enter has the facts of the main row's grammar.
func (s *rowSharing) equalRow(t *rowTable, i int, sharedRows map[*rowTable][]bool) bool {
	m := t.main
	if i >= m.n || t.traced != nil && i >= t.traced.n || m.traced != nil && i >= m.traced.n {
		// A row past the rows of the main table, such as a twin that only the derived program has, has
		// no row to share.
		return false
	}
	if t.unsupported != "" || m.unsupported != "" || t.kind != m.kind || t.class[i] != m.class[i] {
		return false
	}
	if (t.traced == nil) != (m.traced == nil) || t.traced != nil && (t.traced.unsupported != "" || t.traced.class[i] != m.traced.class[i]) {
		return false
	}
	if t.kind == tableTyped {
		if t.base.main != m.base || len(sharedRows[t.base]) <= i || !sharedRows[t.base][i] {
			return false
		}
	}
	if s.entries[i] && s.factsOf(t) != s.factsOf(m) {
		return false
	}
	return true
}

func (s *rowSharing) factsOf(t *rowTable) string {
	for t.base != nil {
		t = t.base
	}
	return s.facts[t.grammar]
}

// edit is a replacement of the source between start and end.
type edit struct {
	start, end int
	text       string
}

// checkOrder checks that the rows of t can be replaced before the statement that links t: after the
// statement that makes t and those that give it its grammar, before those that derive a table from it.
func (s *rowSharing) checkOrder(t *rowTable) error {
	index := map[ast.Stmt]int{}
	for i, st := range s.stmts {
		index[st] = i
	}
	link := index[t.link]
	if index[t.made] > link {
		return fmt.Errorf("internal error: row sharing: %s is linked before it is made", t.name)
	}
	for _, st := range s.stmts {
		es, ok := st.(*ast.ExprStmt)
		if !ok {
			continue
		}
		call, ok := es.X.(*ast.CallExpr)
		if !ok {
			continue
		}
		sel, _ := call.Fun.(*ast.SelectorExpr)
		switch {
		case callName(call) == "SetRules" && len(call.Args) > 0 && identName(call.Args[0]) == t.name,
			callName(call) == "Share" && sel != nil && identName(sel.X) == t.grammar && t.grammar != "":
			if index[st] > link {
				return fmt.Errorf("internal error: row sharing: the grammar of %s is set after it is linked", t.name)
			}
		}
	}
	for _, d := range s.order {
		if d.base == t && index[d.made] < link {
			return fmt.Errorf("internal error: row sharing: %s is derived from %s before it is linked", d.name, t.name)
		}
	}
	return nil
}

// rewrite shares the rows and the units that decide allows. It makes each shared row the row of its
// main table before the statement that links the tables and removes the statements that set its
// fields and those of its traced copy. A unit that only the derived tables reach and that is equal to
// a unit of the program's tables, or to another unit that only they reach, is replaced by it, as a
// typed rule's functions call each other directly. The units that the rest then no longer reaches are
// removed.
func (s *rowSharing) rewrite(decideRow func(table string, row int, equal bool) bool, decideUnit func(name string) bool) ([]byte, error) {
	sharedRows := map[*rowTable][]bool{}
	var edits []edit
	removed := map[ast.Stmt]bool{}
	for _, t := range s.links {
		sharedRows[t] = make([]bool, t.n)
		var alias strings.Builder
		for i := range t.n {
			if !decideRow(t.name, i, s.equalRow(t, i, sharedRows)) {
				continue
			}
			sharedRows[t][i] = true
			fmt.Fprintf(&alias, "\t%s[%d] = %s[%d]\n", t.name, i, t.main.name, i)
			for _, st := range t.stmts[i] {
				removed[st] = true
			}
			if t.traced != nil {
				for _, st := range t.traced.stmts[i] {
					removed[st] = true
				}
			}
		}
		if alias.Len() == 0 {
			continue
		}
		if err := s.checkOrder(t); err != nil {
			return nil, err
		}
		at := s.lineStart(t.link.Pos())
		edits = append(edits, edit{at, at, alias.String()})
	}
	rename := s.mergeUnits(decideUnit)
	if len(removed) == 0 && len(rename) == 0 {
		return s.src, nil
	}
	for st := range removed {
		edits = append(edits, s.lineEdit(st.Pos(), st.End()))
	}
	// The units that the rest no longer reaches.
	before := s.reach(s.roots(), nil, nil, nil)
	after := s.reach(s.roots(), removed, nil, rename)
	gone := map[ast.Node]bool{}
	for i, u := range s.units {
		if before[i] && !after[i] {
			edits = append(edits, s.unitEdit(u))
			gone[u.node()] = true
		}
	}
	// The references to the replaced units, in the code that stays.
	for _, n := range s.roots() {
		edits = s.renameIn(n, removed, gone, rename, edits)
	}
	for i, u := range s.units {
		if after[i] && !gone[u.node()] && !s.isRoot(u) {
			edits = s.renameIn(u.node(), removed, gone, rename, edits)
		}
	}
	slices.SortFunc(edits, func(a, b edit) int {
		if a.start != b.start {
			return b.start - a.start
		}
		return b.end - a.end
	})
	out := slices.Clone(s.src)
	last := len(out) + 1
	for _, e := range edits {
		if e.end > last {
			return nil, fmt.Errorf("internal error: row sharing: overlapping edits at %d", e.start)
		}
		out = slices.Concat(out[:e.start], []byte(e.text), out[e.end:])
		last = e.start
	}
	return out, nil
}

// mergeUnits returns the units that are replaced, each by the unit that replaces it: the units that
// only the derived tables reach, each by the first unit of its class that the program's tables or the
// rest of the code reach, or else by the first unit of its class. A unit with state of its own, and a
// function that builds the tables, is not replaced.
func (s *rowSharing) mergeUnits(decide func(name string) bool) map[int]int {
	derivedStmts := map[ast.Stmt]bool{}
	blocked := map[int]bool{}
	var seeds []ast.Node
	for _, t := range s.order {
		if !s.derived(t) {
			continue
		}
		for _, l := range t.stmts {
			for _, st := range l {
				derivedStmts[st] = true
				seeds = append(seeds, st)
			}
		}
		if t.kind == tableRules {
			for _, cl := range []*ast.CompositeLit{t.spec, t.strs, t.extras} {
				for i, u := range s.units {
					if u.spec != nil && len(u.spec.Values) == 1 && u.spec.Values[0] == cl {
						blocked[i] = true
						seeds = append(seeds, u.node())
					}
				}
			}
		}
	}
	other := s.reach(s.roots(), derivedStmts, blocked, nil)
	fromDerived := s.reach(seeds, nil, nil, nil)
	rep := map[int]int{}
	rename := map[int]int{}
	mergeable := func(u *unit) bool {
		f, isFunc := u.decl.(*ast.FuncDecl)
		return !u.stateful && !(isFunc && s.containers[f])
	}
	for pass := range 2 {
		for i, u := range s.units {
			if !mergeable(u) {
				continue
			}
			only := fromDerived[i] && !other[i]
			if _, ok := rep[u.class]; !ok && (pass == 0 && other[i] || pass == 1 && only) {
				rep[u.class] = i
			}
		}
	}
	for i, u := range s.units {
		if !mergeable(u) || !fromDerived[i] || other[i] {
			continue
		}
		if r, ok := rep[u.class]; ok && r != i && decide(u.name) {
			rename[i] = r
		}
	}
	return rename
}

// derived reports whether t is a table of the insertion or the strict program: linked to a main table,
// or derived from such a table.
func (s *rowSharing) derived(t *rowTable) bool {
	for ; t != nil; t = t.base {
		if t.main != nil {
			return true
		}
	}
	return false
}

// isRoot reports whether the unit is reached by itself: exported, or a function that builds the
// tables.
func (s *rowSharing) isRoot(u *unit) bool {
	if f, ok := u.decl.(*ast.FuncDecl); ok && s.containers[f] {
		return true
	}
	return ast.IsExported(u.name)
}

// roots returns the code that is kept by itself: the declarations that are not units, and the
// exported units and the functions that build the tables.
func (s *rowSharing) roots() []ast.Node {
	var roots []ast.Node
	for _, d := range s.file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if u, ok := s.unitOf[d]; !ok || s.isRoot(s.units[u]) {
				roots = append(roots, d)
			}
		case *ast.GenDecl:
			for _, sp := range d.Specs {
				if u, ok := s.unitOf[sp]; ok && !s.isRoot(s.units[u]) {
					continue
				}
				roots = append(roots, sp)
			}
		}
	}
	return roots
}

// reach returns the units that the nodes reach, without the statements skip and through the units
// other than blocked, with each unit of rename replaced.
func (s *rowSharing) reach(nodes []ast.Node, skip map[ast.Stmt]bool, blocked map[int]bool, rename map[int]int) []bool {
	seen := make([]bool, len(s.units))
	var stack []int
	scan := func(n ast.Node) {
		ast.Inspect(n, func(x ast.Node) bool {
			if st, ok := x.(ast.Stmt); ok && skip[st] {
				return false
			}
			if id, ok := x.(*ast.Ident); ok {
				u := s.unitOfObj(id.Obj)
				if u < 0 || s.units[u].nameIdent() == id {
					return true
				}
				if r, ok := rename[u]; ok {
					u = r
				}
				if !seen[u] && !blocked[u] {
					seen[u] = true
					stack = append(stack, u)
				}
			}
			return true
		})
	}
	for _, n := range nodes {
		scan(n)
	}
	for len(stack) > 0 {
		u := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		scan(s.units[u].node())
	}
	return seen
}

// renameIn appends to edits the replacements of the references in n to the units of rename, outside
// the statements removed and the nodes gone.
func (s *rowSharing) renameIn(n ast.Node, removed map[ast.Stmt]bool, gone map[ast.Node]bool, rename map[int]int, edits []edit) []edit {
	if len(rename) == 0 {
		return edits
	}
	ast.Inspect(n, func(x ast.Node) bool {
		if st, ok := x.(ast.Stmt); ok && removed[st] {
			return false
		}
		if x != nil && gone[x] {
			return false
		}
		if id, ok := x.(*ast.Ident); ok {
			if u := s.unitOfObj(id.Obj); u >= 0 && s.units[u].nameIdent() != id {
				if r, ok := rename[u]; ok {
					o := s.fset.Position(id.Pos()).Offset
					edits = append(edits, edit{o, o + len(id.Name), s.units[r].name})
				}
			}
		}
		return true
	})
	return edits
}

// lineStart returns the offset of the start of the line of p.
func (s *rowSharing) lineStart(p token.Pos) int {
	o := s.fset.Position(p).Offset
	for o > 0 && s.src[o-1] != '\n' {
		o--
	}
	return o
}

// lineEdit returns the edit that removes the lines from that of start to that of end.
func (s *rowSharing) lineEdit(start, end token.Pos) edit {
	e := s.fset.Position(end).Offset
	for e < len(s.src) && s.src[e] != '\n' {
		e++
	}
	if e < len(s.src) {
		e++
	}
	return edit{s.lineStart(start), e, ""}
}

// unitEdit returns the edit that removes the declaration of u with its comment.
func (s *rowSharing) unitEdit(u *unit) edit {
	if u.spec != nil {
		if g := u.decl.(*ast.GenDecl); g.Lparen.IsValid() && len(g.Specs) > 1 {
			start := u.spec.Pos()
			if u.spec.Doc != nil {
				start = u.spec.Doc.Pos()
			}
			return s.lineEdit(start, u.spec.End())
		}
	}
	start := u.decl.Pos()
	var doc *ast.CommentGroup
	switch d := u.decl.(type) {
	case *ast.FuncDecl:
		doc = d.Doc
	case *ast.GenDecl:
		doc = d.Doc
	}
	if doc != nil {
		start = doc.Pos()
	}
	return s.lineEdit(start, u.decl.End())
}

// sharedUnit is a site of RowSharing: a unit that only the derived tables reach, replaced by the
// equal unit.
type sharedUnit string

// SiteLabel names the site by its unit.
func (s sharedUnit) SiteLabel() string { return string(s) }
