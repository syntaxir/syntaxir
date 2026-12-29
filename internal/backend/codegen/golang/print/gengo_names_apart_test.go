package print_test

import (
	"fmt"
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

// numberedName matches a name that ends in a number.
var numberedName = regexp.MustCompile(`^(.*[^0-9])[0-9]+$`)

// scopeNames are the names of one package, each with one place of it: those that its files declare or import, and
// those of the receivers, parameters, results and variables of its functions. A numbered name stands for all of its
// family, whatever its number is.
type scopeNames struct{ outer, locals map[string]string }

// add adds the names that the files of one package declare.
func (n scopeNames) add(t *testing.T, files ...string) {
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
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *goast.FuncDecl:
				if d.Recv == nil && d.Name.Name != "init" {
					put(n.outer, d.Name)
				}
				goast.Inspect(d, local)
			case *goast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *goast.TypeSpec:
						put(n.outer, s.Name)
					case *goast.ValueSpec:
						put(n.outer, s.Names...)
						for _, v := range s.Values {
							goast.Inspect(v, local)
						}
					}
				}
			}
		}
	}
}

// shared returns the names that are both declared or imported and local, sorted.
func (n scopeNames) shared() []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(n.outer)), func(name string) bool { return n.locals[name] == "" })
}

// TestGeneratedNamesApart checks that no local of a function in a generated package has the name of a declaration or
// an import of the package, so that no local can shadow one that its function uses. Numbered names are compared
// without their numbers, which the grammar decides. It reads the parsers of the cases of typed parsers with
// typed-lowering off and on.
//
// No name that a grammar gives reaches the numbered functions or takes the name of another type's constructor: a type
// name starts with an uppercase letter (the checker refuses another), a constructor is named tmk_ or tnew_, then masks
// that start with a lowercase letter, then its type, and the names of rules and fields name no declaration.
func TestGeneratedNamesApart(t *testing.T) {
	t.Parallel()
	declared := map[string]bool{}
	check := func(name string, files ...string) scopeNames {
		t.Helper()
		n := scopeNames{outer: map[string]string{}, locals: map[string]string{}}
		n.add(t, files...)
		for _, x := range n.shared() {
			t.Errorf("%s: the local %s has the name of the declaration %s", name, n.locals[x], n.outer[x])
		}
		for x := range n.outer {
			declared[x] = true
		}
		return n
	}
	control := ""
	for _, c := range slices.Concat(typedLoweringCases, codegentest.ListFieldsCases, codegentest.GeneratedTypesCases(t)) {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		for _, on := range []int{0, 1} {
			files, err := codegentest.Generate(t, g, common.GenOptions{Module: "example.com/names", Package: "names", Start: "main", Lib: common.LibImport,
				Types: true, Recognize: true, Observability: true, Opt: map[string]int{"typed-lowering": on}})
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			generated := map[string][]string{}
			for _, f := range files {
				if path.Ext(f.Path) == ".go" {
					generated[path.Dir(f.Path)] = append(generated[path.Dir(f.Path)], string(f.Content))
				}
				if f.Path == "parser.go" && c.Name == shadowedConverters.Name && on == 1 {
					control = string(f.Content)
				}
			}
			for _, dir := range slices.Sorted(maps.Keys(generated)) {
				check(fmt.Sprintf("%s, typed-lowering %d, %s", c.Name, on, dir), generated[dir]...)
			}
		}
	}
	for _, f := range []string{"conv", "convList", "back", "inv", "act"} {
		if !declared[f+"<n>"] {
			t.Errorf("no parser declares a function %s<n>", f)
		}
	}
	// A converter named like the locals of actions, and an import named like a parameter, are found.
	for _, c := range []struct{ old, new, want string }{
		{`\bconv([0-9]+)\b`, "tv$1", "tv<n>"},
		{`\brt\b`, "p", "p"},
	} {
		n := scopeNames{outer: map[string]string{}, locals: map[string]string{}}
		n.add(t, regexp.MustCompile(c.old).ReplaceAllString(control, c.new))
		if got := strings.Join(n.shared(), " "); got != c.want {
			t.Errorf("with %s for %s, the shared names are %q, not %s", c.new, c.old, got, c.want)
		}
	}
}
