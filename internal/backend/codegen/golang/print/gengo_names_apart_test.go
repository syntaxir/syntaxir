package print_test

import (
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// shadowedConverters calls, with typed-lowering on, the converter of W in an action that has a numbered local before
// the call: word has an error of its own, so its value is unboxed where the action takes it, and the join I gives the
// converter the number of that local.
var shadowedConverters = codegentest.Case{Name: "converters beside numbered locals", Src: `type W = node[string]
type N = node[string]
type I ~ W | N
type P = { K W; V W; N int }
type Out = { P P; I I }
@start
rule main Out = p:pair ";" i:(word / num) $$ => Out{P: $p, I: $i}
rule pair P = k:word "=" v:word => P{K: $k, V: $v, N: 100 / (len($v) - 3)}
rule word W = ([a-z]+) #atomic @error("a word")
rule num N = ([0-9]+) #atomic`, Inputs: []string{"a=b;c", "a=bcde;1", "a=bcd;c", "a=;c", "a=b;", ""}}

// constructorSuffixes has types named as another type with the mask of its fields after it.
var constructorSuffixes = codegentest.Case{Name: "types named like masks of fields", Src: `type W = node[string]
type A = { L []W }
type A_e1 = { L []W }
type A_s1 = { L []W; W W }
type D = { X A; Y A_e1; Z A_s1 }
@start
rule main D = x:a y:b z:c $$ => D{X: $x, Y: $y, Z: $z}
rule a A = xs:word* ";" => A{L: map($xs, (e) => e)}
rule b A_e1 = xs:word* ";" => A_e1{L: map($xs, (e) => e)}
rule c A_s1 = w:word xs:word* ";" => A_s1{L: map($xs, (e) => e), W: $w}
rule word W = [a-z] #atomic`, Inputs: []string{";;a;", "ab;c;def;", "a;b;;", ""}}

// rangeMethodFields has fields named like the methods that keep the ranges of fields, on a struct that has these
// methods, since an action reads a list, a list of lists and a tuple from it.
var rangeMethodFields = codegentest.Case{Name: "fields named like the methods of ranges", Src: `type W = node[string]
type R = { TSetRanges []W; TCopyRanges [][]W; TMoveRanges ([]W, W) }
type Out = { A []W; B [][]W; C ([]W, W); R R }
@start
rule main Out = r:body "." $$ => Out{A: $r.TSetRanges, B: $r.TCopyRanges, C: $r.TMoveRanges, R: $r}
rule body R = a:list "/" b:list* "/" c:pair => R{TSetRanges: $a, TCopyRanges: map($b, (e) => e), TMoveRanges: $c}
rule list []W = "[" w:word* "]" => map($w, (e) => e)
rule pair ([]W, W) = l:list w:word => ($l, $w)
rule word W = [a-z] #atomic`, Inputs: []string{"[a][b]", "[a]/[b][cd]/[ef]g.", "[]//[]a.", "[]/[]/[a]b", ""}}

// streamedStructs streams structs that hold a string node and a list.
var streamedStructs = codegentest.Case{Name: "stream of structs", Src: `type W = node[string]
type P = { K W; L []W }
@start
rule main = p:pair* #stream $$
rule pair P = k:word "=" l:word* ";" => P{K: $k, L: map($l, (e) => e)}
rule word W = [a-z] #atomic`}

// structType matches the declaration of a struct type in a grammar.
var structType = regexp.MustCompile(`(?m)^type (\w+) = \{`)

// numberedName matches a name that ends in a number.
var numberedName = regexp.MustCompile(`^(.*[^0-9])[0-9]+$`)

// scopeNames are the names of one package, each with one place of it: those that its files declare or import, and
// those of the receivers, parameters, results and variables of its functions. A numbered name stands for all of its
// family, whatever its number is. twice are the names that the package declares more than once, with the type for a
// method or a field, methods are the exported methods of each type, and declared are the names of the package's
// declarations, each with one place.
type scopeNames struct {
	outer, locals map[string]string
	twice         []string
	methods       map[string][]string
	declared      map[string]string
}

func newScopeNames() *scopeNames {
	return &scopeNames{outer: map[string]string{}, locals: map[string]string{}, methods: map[string][]string{}, declared: map[string]string{}}
}

// add adds the names that the files of one package, which are all of its files, declare.
func (n *scopeNames) add(t *testing.T, files ...string) {
	t.Helper()
	fset := token.NewFileSet()
	put := func(to map[string]string, ids ...*goast.Ident) {
		for _, id := range ids {
			key := id.Name
			if m := numberedName.FindStringSubmatch(key); m != nil {
				key = m[1] + "<n>"
			}
			if key != "_" {
				to[key] = id.Name + " at " + fset.Position(id.Pos()).String()
			}
		}
	}
	members := map[string]string{}
	declare := func(owner string, ids ...*goast.Ident) {
		for _, id := range ids {
			if id.Name == "_" {
				continue
			}
			to, key, at := n.declared, id.Name, fset.Position(id.Pos()).String()
			if owner != "" {
				to, key = members, owner+"."+key
			}
			if first, ok := to[key]; ok {
				n.twice = append(n.twice, key+" at "+first+" and "+at)
			}
			to[key] = at
		}
	}
	fields := func(lists ...*goast.FieldList) {
		for _, l := range lists {
			if l != nil {
				for _, p := range l.List {
					put(n.locals, p.Names...)
				}
			}
		}
	}
	local := func(x goast.Node) bool {
		switch x := x.(type) {
		case *goast.FuncDecl:
			fields(x.Recv)
		case *goast.FuncType:
			fields(x.TypeParams, x.Params, x.Results)
		case *goast.ValueSpec:
			put(n.locals, x.Names...)
		case *goast.TypeSpec:
			put(n.locals, x.Name)
		case *goast.AssignStmt:
			if x.Tok == token.DEFINE {
				for _, l := range x.Lhs {
					put(n.locals, l.(*goast.Ident))
				}
			}
		case *goast.RangeStmt:
			if x.Tok == token.DEFINE {
				for _, l := range []goast.Expr{x.Key, x.Value} {
					if id, ok := l.(*goast.Ident); ok {
						put(n.locals, id)
					}
				}
			}
		}
		return true
	}
	imported := map[string]*goast.Ident{}
	for i, src := range files {
		f, err := goparser.ParseFile(fset, "file"+strconv.Itoa(i)+".go", src, goparser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range f.Imports {
			id := s.Name
			if id == nil {
				file, err := strconv.Unquote(s.Path.Value)
				if err != nil {
					t.Fatal(err)
				}
				id = &goast.Ident{NamePos: s.Pos(), Name: path.Base(file)}
			}
			put(n.outer, id)
			imported[id.Name] = id
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *goast.FuncDecl:
				switch {
				case d.Recv != nil:
					owner := receiverName(t, d)
					declare(owner, d.Name)
					if d.Name.IsExported() {
						n.methods[owner] = append(n.methods[owner], d.Name.Name)
					}
				case d.Name.Name != "init":
					put(n.outer, d.Name)
					declare("", d.Name)
				}
				goast.Inspect(d, local)
			case *goast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *goast.TypeSpec:
						put(n.outer, s.Name)
						declare("", s.Name)
						if st, ok := s.Type.(*goast.StructType); ok {
							for _, f := range st.Fields.List {
								declare(s.Name.Name, f.Names...)
							}
						}
					case *goast.ValueSpec:
						put(n.outer, s.Names...)
						declare("", s.Names...)
						for _, v := range s.Values {
							goast.Inspect(v, local)
						}
					}
				}
			}
		}
	}
	// An import is in the scope of its file only, but its name is not one that the package may declare.
	for _, name := range slices.Sorted(maps.Keys(imported)) {
		if n.declared[name] != "" {
			declare("", imported[name])
		}
	}
}

// typeHelper matches the name of a helper named after types of the grammar: a prefix, which for the conversion between
// two joins ends in the length of the first with its prefix tjoin_, then masks, then the type or the two joins.
var typeHelper = regexp.MustCompile(`^t[a-z]+(?:Up([0-9]+)|[A-Z][a-z]+)?_(?:[a-z][0-9a-f]+_)*([A-Z]\w*)$`)

// misnamed returns the declarations that hold a _ and an uppercase letter but do not end with the name of one of the
// types, after nothing but a prefix and masks, sorted.
func (n *scopeNames) misnamed(types map[string]string) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(n.declared)) {
		if !afterUnderscore.MatchString(name) {
			continue
		}
		m := typeHelper.FindStringSubmatch(name)
		ok := m != nil && types[m[2]] != ""
		if m != nil && m[1] != "" {
			size, _ := strconv.Atoi(m[1])
			size -= len("tjoin_")
			ok = size > 0 && size < len(m[2]) && m[2][size] == '_' && types[m[2][:size]] != "" && types[m[2][size+1:]] != ""
		}
		if !ok {
			out = append(out, name)
		}
	}
	return out
}

// afterUnderscore matches a name with an uppercase letter after a _, as the name of a type has in a helper's.
var afterUnderscore = regexp.MustCompile(`_[A-Z]`)

// receiverName returns the name of the type of the receiver of the method d.
func receiverName(t *testing.T, d *goast.FuncDecl) string {
	t.Helper()
	x := d.Recv.List[0].Type
	for {
		switch y := x.(type) {
		case *goast.StarExpr:
			x = y.X
		case *goast.IndexExpr:
			x = y.X
		case *goast.IndexListExpr:
			x = y.X
		case *goast.Ident:
			return y.Name
		default:
			t.Fatalf("the receiver of %s has the form %T", d.Name.Name, x)
		}
	}
}

// helperFamilies returns the prefixes of the table of helper_names.go.
func helperFamilies(t *testing.T) []string {
	t.Helper()
	f, err := goparser.ParseFile(token.NewFileSet(), "helper_names.go", nil, goparser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range f.Decls {
		if d, ok := d.(*goast.GenDecl); ok && d.Tok == token.CONST {
			for _, s := range d.Specs {
				for _, v := range s.(*goast.ValueSpec).Values {
					prefix, err := strconv.Unquote(v.(*goast.BasicLit).Value)
					if err != nil {
						t.Fatal(err)
					}
					out = append(out, prefix)
				}
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("helper_names.go has no table of prefixes")
	}
	return out
}

// shared returns the names that are both declared or imported and local, sorted.
func (n *scopeNames) shared() []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(n.outer)), func(name string) bool { return n.locals[name] == "" })
}

// TestGeneratedNamesApart checks three properties of each package that the generator writes. No local of a function has
// the name of a declaration or an import of the package, so that no local can shadow one that its function uses;
// numbered names are compared without their numbers, which the grammar decides. No name is declared twice, methods and
// fields of a type together. And a declaration of the parser package named after a type ends with the type's name, so
// that nothing after it can make it another type's. It reads batch, Document and stream parsers, with the library imported and embedded,
// and parsers whose Recognize and ParseValue have a fast tier.
// The copy of the library in an embedded parser is left out: it is written by hand, and a grammar gives it no name.
//
// The cases must print every family of the table of helper_names.go. TestTypeHelperNames checks the names that types
// of the grammar give.
func TestGeneratedNamesApart(t *testing.T) {
	t.Parallel()
	type form struct {
		name string
		opts common.GenOptions
	}
	typed := func(on int) map[string]int { return map[string]int{"typed-lowering": on} }
	batch := []form{
		{"typed", common.GenOptions{Types: true, Recognize: true, Observability: true, Opt: typed(0)}},
		{"typed-lowering", common.GenOptions{Types: true, Recognize: true, Observability: true, Opt: typed(1)}},
		{"document", common.GenOptions{Types: true, Recognize: true, Observability: true, Document: true}},
	}
	embedded := []form{
		{"embedded", common.GenOptions{Types: true, Recognize: true, Observability: true, Lib: common.LibEmbed, Opt: typed(1)}},
		{"embedded document", common.GenOptions{Types: true, Recognize: true, Observability: true, Lib: common.LibEmbed, Document: true}},
		{"nodes", common.GenOptions{Recognize: true, Observability: true}},
		{"document of nodes", common.GenOptions{Recognize: true, Observability: true, Document: true}},
	}
	stream := []form{
		{"stream", common.GenOptions{Types: true, Recognize: true, Observability: true, Stream: true, Opt: typed(0)}},
		{"stream, typed-lowering", common.GenOptions{Types: true, Recognize: true, Observability: true, Stream: true, Opt: typed(1)}},
		{"stream document", common.GenOptions{Types: true, Recognize: true, Observability: true, Stream: true, Document: true}},
		{"stream of nodes", common.GenOptions{Recognize: true, Stream: true}},
		{"embedded stream", common.GenOptions{Types: true, Recognize: true, Stream: true, Lib: common.LibEmbed}},
	}
	fast := []form{
		{"fast tier", common.GenOptions{Types: true, Recognize: true, Observability: true, Opt: map[string]int{print.FastTier: 1}}},
		{"fast tier, typed-lowering", common.GenOptions{Types: true, Recognize: true, Observability: true, Opt: map[string]int{print.FastTier: 1, "typed-lowering": 1}}},
		{"embedded typed fast tier", common.GenOptions{Types: true, Lib: common.LibEmbed, Opt: map[string]int{print.FastTier: 1, "typed-lowering": 1}}},
		{"embedded fast tier", common.GenOptions{Recognize: true, Lib: common.LibEmbed, Opt: map[string]int{print.FastTier: 1}}},
	}
	printed, methods := map[string]bool{}, map[string]bool{}
	control := map[string]string{}
	check := func(c codegentest.Case, forms []form) {
		t.Helper()
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		for _, f := range forms {
			opts := f.opts
			opts.Module, opts.Package, opts.Start = "example.com/names", "names", "main"
			if opts.Lib != common.LibEmbed {
				opts.Lib = common.LibImport
			}
			files, err := codegentest.Generate(t, g, opts)
			if err != nil {
				t.Fatalf("%s, %s: %v", c.Name, f.name, err)
			}
			generated := map[string][]string{}
			for _, file := range files {
				dir := path.Dir(file.Path)
				if path.Ext(file.Path) != ".go" || dir == print.EmbeddedLibDir {
					continue
				}
				generated[dir] = append(generated[dir], string(file.Content))
				control[c.Name+", "+f.name+", "+file.Path] = string(file.Content)
			}
			types := newScopeNames()
			types.add(t, generated["types"]...)
			for _, dir := range slices.Sorted(maps.Keys(generated)) {
				n := newScopeNames()
				n.add(t, generated[dir]...)
				if dir != "types" {
					for _, x := range n.misnamed(types.declared) {
						t.Errorf("%s, %s, %s: %s does not end with a type after a prefix and masks", c.Name, f.name, dir, x)
					}
				}
				for _, x := range n.shared() {
					t.Errorf("%s, %s, %s: the local %s has the name of the declaration %s", c.Name, f.name, dir, n.locals[x], n.outer[x])
				}
				for _, x := range n.twice {
					t.Errorf("%s, %s, %s: declared twice: %s", c.Name, f.name, dir, x)
				}
				// A field of a grammar may have the name of any method, so the generator must know them all.
				for _, s := range structType.FindAllStringSubmatch(c.Src, -1) {
					for _, m := range n.methods[s[1]] {
						methods[m] = true
						if !print.LibMethodNames[m] {
							t.Errorf("%s, %s, %s: the method %s of %s is not in LibMethodNames", c.Name, f.name, dir, m, s[1])
						}
					}
				}
				for x := range n.outer {
					printed[x] = true
				}
			}
		}
	}
	for _, c := range slices.Concat(typedLoweringCases, []codegentest.Case{rangeMethodFields}, codegentest.ListFieldsCases, codegentest.TypedInsertionCases(), codegentest.GeneratedTypesCases(t)) {
		check(c, batch)
	}
	for _, c := range []codegentest.Case{shadowedConverters, constructorSuffixes, rangeMethodFields} {
		check(c, embedded)
	}
	for _, c := range append(codegentest.FrameLiveStreamCases(), streamedStructs) {
		check(c, stream)
	}
	for _, c := range slices.Concat(codegentest.FastTierCases(), codegentest.FastGrowthCases()) {
		check(c.Case, fast)
	}
	for _, c := range append([]codegentest.Case{{Name: "typed values", Src: typedFastValues}, shadowedConverters}, typedLoweringCases...) {
		check(c, fast)
	}
	for _, f := range helperFamilies(t) {
		if !printed[f+"<n>"] {
			t.Errorf("no case prints a function of the family %s of helper_names.go", f)
		}
	}
	for _, m := range slices.Sorted(maps.Keys(print.LibMethodNames)) {
		// The embedded Span gives the other names.
		if !methods[m] && !slices.Contains([]string{"Range", "Span", "Start", "End"}, m) {
			t.Errorf("no case prints the method %s of LibMethodNames", m)
		}
	}
	// Each kind of clash is found: a converter named like the locals of actions, an import named like a parameter, a
	// type's constructor named like another's for a mask, one with its mask after the type, and a field named like a
	// method.
	for _, c := range []struct{ file, old, new, shared, twice, misnamed string }{
		{shadowedConverters.Name + ", typed-lowering, parser.go", `\bconv([0-9]+)\b`, "tv$1", "tv<n>", "", ""},
		{shadowedConverters.Name + ", typed-lowering, parser.go", `\brt\b`, "p", "p", "", ""},
		{constructorSuffixes.Name + ", typed, parser.go", `\btmk_e1_A\b`, "tmk_A_e1", "", "tmk_A_e1", ""},
		{constructorSuffixes.Name + ", typed, parser.go", `\btmk_e1_A_s1\b`, "tmk_A_s1_e1", "", "", "tmk_A_s1_e1"},
		{rangeMethodFields.Name + ", typed, types/types.go", `\bTSetRanges_\b`, "TSetRanges", "", "R.TSetRanges", ""},
	} {
		src := control[c.file]
		changed := regexp.MustCompile(c.old).ReplaceAllString(src, c.new)
		if changed == src {
			t.Errorf("%s has no %s", c.file, c.old)
			continue
		}
		n := newScopeNames()
		n.add(t, changed)
		var twice []string
		for _, x := range n.twice {
			name, _, _ := strings.Cut(x, " ")
			twice = append(twice, name)
		}
		if got := strings.Join(n.shared(), " "); got != c.shared {
			t.Errorf("with %s for %s, the shared names are %q, not %q", c.new, c.old, got, c.shared)
		}
		if got := strings.Join(twice, " "); got != c.twice {
			t.Errorf("with %s for %s, the names declared twice are %q, not %q", c.new, c.old, got, c.twice)
		}
		if path.Base(c.file) != "types.go" {
			types := newScopeNames()
			types.add(t, control[strings.TrimSuffix(c.file, "parser.go")+"types/types.go"])
			if got := strings.Join(n.misnamed(types.declared), " "); got != c.misnamed {
				t.Errorf("with %s for %s, the misnamed declarations are %q, not %q", c.new, c.old, got, c.misnamed)
			}
		}
	}
}

// TestTypeHelperNames checks that the helpers named after types of the grammar have names of their own, whatever the
// types are called: a type name starts with an uppercase letter and may hold any mask, kind or other type's name
// after it. None of them is a numbered name, so none is a local or in a family of helper_names.go.
func TestTypeHelperNames(t *testing.T) {
	t.Parallel()
	types := []string{"A", "B", "A_A", "A_B", "B_A", "A_A_A", "A_A_B", "A_e1", "A_s1", "A_s1_e1", "E1_A", "S1_e1_A", "A_e1_A",
		"Node", "Node_A", "Hit_A", "Up7_A", "Up7_A_A", "Up_tjoin_A", "A1", "A_1", "A11"}
	names := print.TypeHelperNames(types)
	seen := map[string]bool{}
	prefixed := regexp.MustCompile(`^t[a-z]+([A-Z][a-z]+[0-9]*)?_`)
	for _, name := range names {
		if seen[name] {
			t.Errorf("two helpers have the name %s", name)
		}
		seen[name] = true
		if !prefixed.MatchString(name) {
			t.Errorf("the helper %s does not have its prefix and a _ before the type", name)
		}
	}
}
