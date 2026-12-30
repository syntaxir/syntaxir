package print_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// ruleEndsReport is what a parse of the memory test of the rule ends leaves when it ends: the memory
// count, with the parts of it that the record of the values made, the working stack and the chunks of
// side records count, the number of values still in that record, the side records taken, the other
// storage that nodes took outside the slabs, the memo and the error. A parse that a failed action stops
// reports the storage and the error alone.
type ruleEndsReport struct {
	Used, Made, Kids, Sides uint64
	Live                    int
	SideRecords             int
	Storage                 string
	Memo                    string
	Err                     string
}

// rest is the memory count without the parts that rule-ends may change: the chunks of nodes, pointers
// and fields, the memo and the input.
func (r ruleEndsReport) rest() uint64 { return r.Used - r.Made - r.Kids - r.Sides }

// ruleEndsMemoryMain is the program of the test: for each input it prints the JSON list of the reports
// of each form, those of a parse, of a new Document's parse and of the parse after an edit that deletes
// the first character.
const ruleEndsMemoryMain = `package main

import (
	"encoding/json"
	"fmt"
	"os"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
IMPORTS)

type report struct {
	Used, Made, Kids, Sides uint64
	Live                    int
	SideRecords             int
	Storage                 string
	Memo                    string
	Err                     string
}

// observe runs a parse and returns its report.
func observe(parse func() error) report {
	var r report
	var storage valueimpl.StorageCounts
	sxirrt.SideBytes = 0
	sxirrt.EndHook = func(used, made, kids uint64, live int) {
		r.Used, r.Made, r.Kids, r.Sides, r.Live = used, made, kids, sxirrt.SideBytes, live
	}
	sxirrt.SetMemoReport(&r.Memo)
	sxirrt.SetStorageReport(&storage)
	r.Err = fmt.Sprint(parse())
	sxirrt.SetStorageReport(nil)
	sxirrt.SetMemoReport(nil)
	sxirrt.EndHook = nil
	r.SideRecords, storage.SideRecords = storage.SideRecords, 0
	r.Storage = fmt.Sprintf("%+v", storage)
	return r
}

var limits = sxirruntime.WithLimits(sxirruntime.Limits{Memory: 1 << 40})

var forms = []func(s string) []report{
FORMS}

func main() {
	var inputs [][]byte
	data, err := os.ReadFile(os.Args[1])
	if err == nil {
		err = json.Unmarshal(data, &inputs)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	out := json.NewEncoder(os.Stdout)
	for _, in := range inputs {
		var all [][]report
		for _, form := range forms {
			all = append(all, form(string(in)))
		}
		out.Encode(all)
	}
}
`

const ruleEndsMemoryForm = `	func(s string) []report {
		out := []report{observe(func() error { _, err := PKG.Parse(s, limits); return err })}
		d, err := PKG.NewDocument(s, limits)
		if err != nil {
			return append(out, report{Err: err.Error()})
		}
		out = append(out, observe(func() error { _, err := d.Parse(); return err }))
		if s != "" {
			d.Edit(0, 1, "")
			out = append(out, observe(func() error { _, err := d.Parse(); return err }))
		}
		return out
	},
`

// ruleEndsMemoryLib returns a copy of the library whose parses call EndHook where they report the memo and
// add the chunks of side records that they take to SideBytes.
func ruleEndsMemoryLib(t *testing.T) string {
	t.Helper()
	patched := 0
	lib := codegentest.LibCopyWith(t, func(name, src string) string {
		if name == "lib.go" {
			const chunk = "\t\tp.memUsed += nodeChunk * sideBytes\n"
			patched += strings.Count(src, chunk)
			return strings.Replace(src, chunk, chunk+"\t\tSideBytes += nodeChunk * sideBytes\n", 1)
		}
		if name != "units.go" {
			return src
		}
		const head = "func (p *Parser) reportMemo(entries []string) {\n"
		patched += strings.Count(src, head)
		return strings.Replace(src, head, head+`	if EndHook != nil && p.Control != nil {
		EndHook(p.Control.memoryUsed(), uint64(cap(p.created))*ptrBytes, uint64(cap(p.KidStack))*ptrBytes, len(p.created))
	}
`, 1)
	}, map[string]string{"zz_hooks.go": "package libgo\n\nvar EndHook func(used, made, kids uint64, live int)\n\nvar SideBytes uint64\n"})
	if patched != 2 {
		t.Fatalf("the library has %d places of the hooks, want 2: reportMemo in units.go and the chunk of NewSide in lib.go", patched)
	}
	return lib
}

// TestRuleEndsMemory compares what parses with and without rule-ends count and keep: the memory count
// with rule-ends is at most the one without, and differs by what the record of the values made, the
// working stack and the chunks of side records count; the other storage of nodes and the memo are equal;
// and no value stays in the record, for one rule and for a thousand, in a parse, a Document's parse and
// its parse after an edit; and so for the lines of Operators Rules, with one application and with a
// thousand. The side records of rules are equal. The library's application attaches the captures of an
// operator to the tuple that is its value, which takes a side record, also where the action does not read
// the operator. The line's own end does not: it takes one less at each such application, and at no other. The negative control is a parser whose ends, of rules or of lines, do not drop what their actions recorded.
func TestRuleEndsMemory(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated parsers")
	}
	const many = 1000
	// A struct in a struct, a zero struct as a field and one beside a scalar: their ends drop. The
	// others make their value alone, return a zero struct, find one in a list, or are memoized.
	dropping := [][2]string{{"", "nab "}, {"", "qhab "}, {"", "zhab "}}
	items := append(slices.Clone(dropping), [][2]string{{"", "mab "}, {"", "uhab "}, {"", "bhab "}, {"", "2ab! "}, {"", "Aa,b "}, {"", "(ab c) "}, {"", "[[]] "}, {"", "Bab! "}, {"", "C12. "}}...)
	t.Run("rules", func(t *testing.T) {
		t.Parallel()
		testRuleEndsMemory(t, codegentest.RuleEnds, codegentest.RuleEndsInputs, items, dropping, nil, many, true)
	})
	// An application whose action makes a struct in a struct, and one that makes a scalar of structs. The
	// others make their value alone or have the library's application.
	droppingLines := [][2]string{{"c1", "+2"}, {"c1", "*2"}}
	// An application whose action reads a capture of the operator and not the operator.
	unread := [][2]string{{"m1", "[2]"}}
	lines := append(slices.Concat(droppingLines, unread), [][2]string{{"m1", "+2"}, {"m1", "!"}, {"r1a", ",A"}, {"s1", "+a"}, {"g1", "+2"}, {"n1", "+2"}, {"e", "+1"}}...)
	t.Run("lines", func(t *testing.T) {
		t.Parallel()
		testRuleEndsMemory(t, codegentest.LineEnds, codegentest.LineEndsInputs, lines, droppingLines, unread, many, false)
	})
}

// testRuleEndsMemory is TestRuleEndsMemory for the grammar src on inputs and on each item, a text and one that
// follows it once and many times. A parser whose ends drop nothing must keep more on those of dropping, and a
// parse must have an entry in its memo and record fewer values made if rules. An input of items takes a side
// record less with rule ends for each time that it repeats an item of unread, and as many for the other items;
// an example takes at most as many, and as many if rules.
func testRuleEndsMemory(t *testing.T, src string, examples []string, items, dropping, unread [][2]string, many int, rules bool) {
	goBin := skipRunsGoBin(t)
	g, err := parseTest(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name string, content []byte) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const on, off, kept = 0, 1, 2
	var imports, forms strings.Builder
	for k, pkg := range []string{"on", "off", "kept"} {
		opts := common.GenOptions{Package: pkg, Start: "main", Document: true}
		if k != off {
			opts = ruleEndOptions(opts)
		}
		code, err := codegentest.GenerateCode(t, g, opts)
		if err != nil {
			t.Fatal(err)
		}
		if k == kept {
			drop := []byte("c.DropCreated()")
			if !bytes.Contains(code, drop) {
				t.Fatal("no rule end drops what its action recorded")
			}
			code = bytes.ReplaceAll(code, drop, []byte("_ = c"))
		}
		write(pkg+"/parser.go", code)
		fmt.Fprintf(&imports, "\t\"ruleends/%s\"\n", pkg)
		forms.WriteString(strings.ReplaceAll(ruleEndsMemoryForm, "PKG", pkg))
	}
	inputs := slices.Clone(examples)
	// fewer holds the side records that the parse of an input does not take with rule ends, where that is known.
	fewer := map[string]int{}
	for _, item := range items {
		inputs = append(inputs, item[0]+item[1], item[0]+strings.Repeat(item[1], many))
		fewer[item[0]+item[1]], fewer[item[0]+strings.Repeat(item[1], many)] = 0, 0
	}
	for _, item := range unread {
		fewer[item[0]+item[1]], fewer[item[0]+strings.Repeat(item[1], many)] = 1, many
	}
	var data [][]byte
	for _, in := range inputs {
		data = append(data, []byte(in))
	}
	list, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	write("inputs.json", list)
	write("go.mod", []byte(codegentest.GoModAt("ruleends", ruleEndsMemoryLib(t))))
	write("main.go", []byte(strings.NewReplacer("IMPORTS", imports.String(), "FORMS", forms.String()).Replace(ruleEndsMemoryMain)))
	cmd := childexec.Command(goBin, "run", ".", "inputs.json")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, codegentest.Clip(stderr.String(), 4000))
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	saved, memos, caught := false, 0, map[string]bool{}
	for _, in := range inputs {
		var forms [][]ruleEndsReport
		if err := dec.Decode(&forms); err != nil {
			t.Fatalf("%.40q: %v", in, err)
		}
		if len(forms) != 3 || len(forms[on]) != len(forms[off]) || len(forms[on]) != len(forms[kept]) {
			t.Fatalf("%.40q: the forms made different parses", in)
		}
		for i, a := range forms[on] {
			b, name := forms[off][i], fmt.Sprintf("%.40q (%d bytes), %s", in, len(in), []string{"parse", "document", "edit"}[i])
			if a.Err != b.Err {
				t.Errorf("%s: the error is %s with rule ends and %s without", name, a.Err, b.Err)
			}
			if a.Live != 0 || b.Live != 0 {
				t.Errorf("%s: %d values made stay recorded with rule ends and %d without", name, a.Live, b.Live)
			}
			if a.Used > b.Used || a.rest() != b.rest() {
				t.Errorf("%s: the memory is %d with rule ends (%d made, %d stack, %d side records) and %d without (%d made, %d stack, %d side records)", name, a.Used, a.Made, a.Kids, a.Sides, b.Used, b.Made, b.Kids, b.Sides)
			}
			if a.SideRecords > b.SideRecords || rules && a.SideRecords != b.SideRecords {
				t.Errorf("%s: %d side records with rule ends and %d without", name, a.SideRecords, b.SideRecords)
			}
			// The parses of a Document report no storage.
			if n, ok := fewer[in]; ok && i == 0 && b.SideRecords-a.SideRecords != n {
				t.Errorf("%s: %d side records with rule ends and %d without, want %d less", name, a.SideRecords, b.SideRecords, n)
			}
			if a.Storage != b.Storage {
				t.Errorf("%s: the storage is %s with rule ends and %s without", name, a.Storage, b.Storage)
			}
			if a.Memo != b.Memo {
				t.Errorf("%s: the memo is\n%s\nwith rule ends and\n%s\nwithout", name, codegentest.Clip(a.Memo, 1000), codegentest.Clip(b.Memo, 1000))
			}
			saved = saved || a.Made < b.Made
			memos += strings.Count(a.Memo, "entry ")
		}
		if c := forms[kept][0]; c.Live >= many && c.Used > forms[off][0].Used {
			caught[in] = true
		}
	}
	if rules && !saved {
		t.Error("no parse with rule ends records fewer values made than the one without")
	}
	if rules && memos == 0 {
		t.Error("no parse has an entry in its memo")
	}
	for _, item := range dropping {
		if !caught[item[0]+strings.Repeat(item[1], many)] {
			t.Errorf("%d times %q: a parser whose ends drop nothing keeps no more than the one without rule ends", many, item)
		}
	}
}
