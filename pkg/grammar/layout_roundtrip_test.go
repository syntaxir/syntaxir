package grammar_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// TestFormatLayoutLineBreaks formats valid grammars whose source layout or owned comments, built
// by hand, put a line break where the syntax ends a statement: a line comment, a gap over several
// lines or a block comment over several lines in an expression, a type or an action that stands
// in a declaration, a field, a statement of a block or a line of an Operators Rule, or before it.
// The parser builds no such layout, as a line break there ends the statement. Format writes the
// part between parentheses, or the comments after the delimiter that opens the body of a type
// definition, so the text parses back to the same grammar.
func TestFormatLayoutLineBreaks(t *testing.T) {
	t.Parallel()
	block := func() *ast.Comment {
		return &ast.Comment{Text: "/* c */", Pos: ast.Pos{Line: 2, Col: 1}, End: ast.Pos{Line: 2, Col: 8}}
	}
	line := func() *ast.Comment {
		return &ast.Comment{Text: "// c", Pos: ast.Pos{Line: 1, Col: 10}, End: ast.Pos{Line: 1, Col: 14}}
	}
	lit := func(s string) *ast.Literal { return &ast.Literal{Value: s} }
	// lead returns e with a gap over lines 1 to 3 before it, which holds c.
	lead := func(e ast.Expr, c *ast.Comment) ast.Expr {
		e.(ast.SourceNode).Source().Layout = &ast.SourceLayout{Lead: &ast.Gap{PreviousLine: 1, NextLine: 3, Comments: []*ast.Comment{c}}}
		return e
	}
	// sum returns 1 + 2 with c in a gap over lines 1 to 3 before the operator.
	sum := func(c *ast.Comment) *ast.Binary {
		b := &ast.Binary{Op: "+", L: &ast.IntLit{Value: 1}, R: &ast.IntLit{Value: 2}}
		b.Layout = &ast.SourceLayout{OpGap: &ast.Gap{PreviousLine: 1, NextLine: 3, Comments: []*ast.Comment{c}}}
		return b
	}
	// before returns x with the comment c written before it on its line.
	before := func(x ast.SourceNode, c *ast.Comment) {
		x.Source().Layout = &ast.SourceLayout{Before: []*ast.Comment{c}}
	}
	// list returns the type []int with c before int.
	list := func(c *ast.Comment) *ast.ListType {
		elem := &ast.TypeRef{Name: "int"}
		before(elem, c)
		return &ast.ListType{Elem: elem}
	}
	rule := func(e ast.Expr) *ast.RuleDef { return &ast.RuleDef{Name: "main", Expr: e} }

	multiline := &ast.Comment{Text: "/* x\n y */"}
	b := lit("b")
	before(b, multiline)
	repeat := &ast.Repeat{Expr: lit("a"), Min: 0, Max: -1}
	repeat.Layout = &ast.SourceLayout{OpGap: &ast.Gap{PreviousLine: 1, NextLine: 3, Comments: []*ast.Comment{block()}}}
	listBlockLine := list(line())
	typed := rule(lit("a"))
	typed.Type = listBlockLine
	predicate := &ast.Predicate{Action: &ast.Block{Statements: []ast.ActionExpr{
		&ast.Bind{Name: "x", Value: sum(line())},
		&ast.Binary{Op: ">", L: &ast.VarRef{Name: "x"}, R: sum(block())},
	}}}

	// owned returns x with comments that it owns over two lines, which Format writes before it.
	owned := func(x ast.SourceNode) ast.SourceNode {
		x.Source().LeadingComments = "a\nb"
		return x
	}
	ownedStruct := owned(&ast.StructType{Fields: []*ast.Field{{Name: "A", Type: &ast.TypeRef{Name: "int"}}}}).(*ast.StructType)
	ownedLineStruct := owned(&ast.StructType{OneLine: true, CloseBreak: &ast.LineBreak{}, Fields: []*ast.Field{{Name: "A", Type: &ast.TypeRef{Name: "int"}}}}).(*ast.StructType)
	lineStruct := &ast.StructType{}
	before(lineStruct, line())
	// after returns e with the comment c written after it on its line.
	after := func(e ast.Expr, c *ast.Comment) ast.Expr {
		e.(ast.SourceNode).Source().Layout = &ast.SourceLayout{After: []*ast.Comment{c}}
		return e
	}
	bodyBeforeAction := rule(&ast.Seq{Items: []ast.Expr{lit("a"), after(lit("b"), line())}})
	bodyBeforeAction.Action = &ast.IntLit{Value: 1}

	for _, tc := range []struct {
		name string
		decl ast.Decl
	}{
		{"owned comments over lines before a rule body", rule(owned(lit("a")).(ast.Expr))},
		{"owned comments over lines before a var value", &ast.VarDef{Name: "v", Value: owned(&ast.IntLit{Value: 1}).(ast.ActionExpr)}},
		{"owned comments over lines before an alias type", &ast.TypeAlias{Name: "T", Type: owned(&ast.TypeRef{Name: "int"}).(ast.TypeExpr)}},
		{"owned comments over lines before a struct type", &ast.TypeDef{Name: "T", Type: ownedStruct}},
		{"owned comments over lines before a struct type on one line", &ast.TypeDef{Name: "T", Type: ownedLineStruct}},
		{"owned comments over lines before a node type", &ast.TypeDef{Name: "T", Type: owned(&ast.TypeApp{Name: "node", Args: []ast.TypeExpr{&ast.TypeRef{Name: "int"}}}).(ast.TypeExpr)}},
		{"line comment before a struct type", &ast.TypeDef{Name: "T", Type: lineStruct}},
		{"line comment after a rule body before its action", bodyBeforeAction},
		{"line comment after an operand before its action", rule(&ast.OperatorsRule{
			Operands: []*ast.OperatorsRuleOperand{{Expr: &ast.Seq{Items: []ast.Expr{lit("1"), after(lit("2"), line())}}, Action: &ast.IntLit{Value: 1}}},
		})},
		{"block comment over lines before a choice alternative", rule(&ast.Choice{Alts: []ast.Expr{lit("a"), lead(lit("b"), block())}})},
		{"line comment before a choice alternative", rule(&ast.Choice{Alts: []ast.Expr{lit("a"), lead(lit("b"), line())}})},
		{"line comment before an operator of a rule action", &ast.RuleDef{Name: "main", Expr: lit("a"), Action: sum(line())}},
		{"block comment over several lines in a sequence", rule(&ast.Seq{Items: []ast.Expr{lit("a"), b}})},
		{"gap over lines after a capture name", rule(&ast.Capture{Name: "x", Expr: lead(lit("b"), block())})},
		{"gap over lines before a repetition operator", rule(repeat)},
		{"gap over lines before an operator of a var value", &ast.VarDef{Name: "v", Value: sum(block())}},
		{"line comment in a rule type", typed},
		{"line comment in a var type", &ast.VarDef{Name: "v", Type: list(line()), Value: &ast.ListConstructor{Elem: &ast.TypeRef{Name: "int"}}}},
		{"line comment in an alias type", &ast.TypeAlias{Name: "T", Type: list(line())}},
		{"line comment in a field type", &ast.TypeDef{Name: "T", Type: &ast.StructType{Fields: []*ast.Field{{Name: "A", Type: list(line())}}}}},
		{"line comments in the statements of a block", rule(&ast.Seq{Items: []ast.Expr{lit("a"), predicate}})},
		{"line comments in the lines of an Operators Rule", rule(&ast.OperatorsRule{
			Skip:     lead(lit("s"), line()),
			Operands: []*ast.OperatorsRuleOperand{{Expr: lead(lit("1"), line()), Action: sum(line())}},
			Levels: []*ast.OperatorsRuleLevel{{Operators: []*ast.OperatorsRuleOperator{
				{Kind: "infix", Assoc: "left", Expr: lead(lit("+"), line()), Action: sum(line())},
			}}},
		})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &ast.Grammar{File: ast.File{Decls: []ast.Decl{tc.decl}}}
			if err := ast.Validate(g); err != nil {
				t.Fatalf("the grammar is not valid: %v", err)
			}
			if msg := roundTrip(g); msg != "" {
				t.Error(msg)
			}
		})
	}
}

// TestValidateLayoutCommentTokens checks that validation rejects a comment of the source layout
// whose text the lexer would not read as that comment, which Format would write as it is: text
// that holds tokens other than comments, a line comment with a line terminator in it, a block
// comment that is not closed or closes early, or the text of a run of comments that is not its
// comments separated by white space on one line.
func TestValidateLayoutCommentTokens(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		c    *ast.Comment
		bad  bool
	}{
		{"line comment", &ast.Comment{Text: "// c"}, false},
		{"block comment", &ast.Comment{Text: "/* c */"}, false},
		{"nested block comment", &ast.Comment{Text: "/* a /* b */ c */"}, false},
		{"block comment over lines", &ast.Comment{Text: "/* a\n b */"}, false},
		{"run", &ast.Comment{Text: "/*a*/ \t/*b*/", Run: []*ast.Comment{{Text: "/*a*/"}, {Text: "/*b*/"}}}, false},
		{"empty text", &ast.Comment{}, true},
		{"not a comment", &ast.Comment{Text: "x"}, true},
		{"token after a block comment", &ast.Comment{Text: "/* c */ x"}, true},
		{"line comment over lines", &ast.Comment{Text: "// a\nb"}, true},
		{"line comment with a line terminator", &ast.Comment{Text: "// a\n"}, true},
		{"open block comment", &ast.Comment{Text: "/* a"}, true},
		{"open nested block comment", &ast.Comment{Text: "/* a /* b */"}, true},
		{"text after a closed block comment", &ast.Comment{Text: "/* a */ b */"}, true},
		{"two comments without a run", &ast.Comment{Text: "/*a*/ /*b*/"}, true},
		{"two comments without a space", &ast.Comment{Text: "/*a*//*b*/", Run: []*ast.Comment{{Text: "/*a*/"}, {Text: "/*b*/"}}}, true},
		{"run text with a token", &ast.Comment{Text: "/*a*/ x /*b*/", Run: []*ast.Comment{{Text: "/*a*/"}, {Text: "/*b*/"}}}, true},
		{"run text over lines", &ast.Comment{Text: "/*a*/\n/*b*/", Run: []*ast.Comment{{Text: "/*a*/"}, {Text: "/*b*/"}}}, true},
		{"run entry of two comments", &ast.Comment{Text: "/*a*/ /*b*/", Run: []*ast.Comment{{Text: "/*a*/ /*b*/"}}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &ast.Literal{Value: "b"}
			b.Layout = &ast.SourceLayout{Before: []*ast.Comment{tc.c}}
			g := &ast.Grammar{File: ast.File{Decls: []ast.Decl{
				&ast.RuleDef{Name: "main", Expr: &ast.Seq{Items: []ast.Expr{&ast.Literal{Value: "a"}, b}}},
			}}}
			err := ast.Validate(g)
			if !tc.bad {
				if err != nil {
					t.Fatalf("Validate: %v", err)
				}
				if msg := roundTrip(g); msg != "" {
					t.Error(msg)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "comment text is not one comment") || !strings.Contains(err.Error(), ".layout.before[0]") {
				t.Fatalf("Validate = %v, want the error of a comment that is not one comment at .layout.before[0]", err)
			}
		})
	}
}

// TestLayoutOfParsedGrammarsValidates checks that the layout that the parser builds passes
// validation: every checked-in grammar, and each with comments of every kind written between
// its tokens, loads to a grammar that Validate accepts.
func TestLayoutOfParsedGrammarsValidates(t *testing.T) {
	t.Parallel()
	for path, src := range checkedInGrammars(t) {
		for _, variant := range commentVariants(src) {
			g, err := grammar.Load(grammar.FromString(path, variant))
			if err != nil {
				continue // a comment where the syntax takes none
			}
			if err := ast.Validate(g); err != nil {
				t.Errorf("%s: the parsed grammar is not valid: %v\n%s", path, err, variant)
				return
			}
		}
	}
}

// TestFormatParsedLayoutWritesNoGroups checks that Format writes no parentheses of its own for
// the layout that the parser builds: every checked-in grammar, and each with comments of every
// kind written between its tokens, formats to text that parses back to the same tree, groups
// included.
func TestFormatParsedLayoutWritesNoGroups(t *testing.T) {
	t.Parallel()
	loaded := 0
	for path, src := range checkedInGrammars(t) {
		for _, variant := range commentVariants(src) {
			g, err := grammar.Load(grammar.FromString(path, variant))
			if err != nil {
				continue // a comment where the syntax takes none
			}
			loaded++
			text := grammar.Format(g)
			back, err := grammar.Load(grammar.FromString(path, text))
			if err != nil {
				t.Errorf("%s: the formatted grammar does not parse: %v\n%s", path, err, text)
				return
			}
			if want, got := treeWithGroups(t, g), treeWithGroups(t, back); want != got {
				t.Errorf("%s: the formatted grammar parses back to another tree\nsource:\n%s\nformatted:\n%s", path, variant, text)
				return
			}
		}
	}
	if loaded == 0 {
		t.Fatal("no grammar with comments loads")
	}
	t.Logf("%d grammars with comments", loaded)
}

// checkedInGrammars returns the checked-in grammars that load, by path.
func checkedInGrammars(t *testing.T) map[string]string {
	t.Helper()
	out, err := exec.Command("git", "-C", codegentest.ModuleRoot(), "ls-files", "*.sxir").Output()
	if err != nil {
		t.Skip("git ls-files:", err)
	}
	grammars := map[string]string{}
	for _, path := range strings.Fields(string(out)) {
		data, err := os.ReadFile(filepath.Join(codegentest.ModuleRoot(), path))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := grammar.Load(grammar.FromBytes(path, data)); err == nil {
			grammars[path] = string(data)
		}
	}
	if len(grammars) < 10 {
		t.Fatalf("only %d checked-in grammars load", len(grammars))
	}
	return grammars
}

// commentVariants returns copies of src with a comment written at commentPositions spaces and
// line ends spread over the text: a block comment, a line comment and a block comment over two
// lines, at each.
// A comment may land in a string or a comment, or where the syntax takes none; the caller skips
// the copies that do not load.
func commentVariants(src string) []string {
	comments := []string{" /* c */ ", " // c\n", " /* c\n d */ "}
	var at []int
	for i := 0; i < len(src); i++ {
		if src[i] == ' ' || src[i] == '\n' {
			at = append(at, i)
		}
	}
	step := max(1, len(at)/commentPositions)
	var variants []string
	for k := 0; k < len(at); k += step {
		i := at[k]
		for _, c := range comments {
			variants = append(variants, src[:i]+c+src[i+1:])
		}
	}
	return variants
}

// treeWithGroups returns the JSON form of g without its source ranges, which keeps the groups
// that Format writes.
func treeWithGroups(t *testing.T, g *ast.Grammar) string {
	t.Helper()
	data, err := ast.MarshalJSON(g)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	var strip func(any)
	strip = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, x := range v {
				if k == "source" || strings.HasSuffix(k, "Source") {
					delete(v, k)
				} else {
					strip(x)
				}
			}
		case []any:
			for _, x := range v {
				strip(x)
			}
		}
	}
	strip(v)
	data, err = json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
