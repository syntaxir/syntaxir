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
// count, with the parts of it that the record of the values made and the working stack, each at the most that
// it held at once, and the chunks of nodes, pointers, fields and side records count, the number of values
// still in that record, the numbers of nodes, pointers, fields and side records taken from the chunks, the
// other storage that nodes took, the memo and the error. A parse that a failed action stops reports what it took, the storage and the error alone.
type ruleEndsReport struct {
	Used, Made, Kids uint64
	Chunks           [4]uint64
	Live             int
	Taken            slabCounts
	Storage          string
	Memo             string
	Err              string
}

// slabCounts are numbers of nodes, pointers, fields and side records, in this order.
type slabCounts [4]int

// atMost reports whether no number of c is larger than that of d.
func (c slabCounts) atMost(d slabCounts) bool {
	for i, n := range c {
		if n > d[i] {
			return false
		}
	}
	return true
}

// times returns the numbers of c, each n times.
func (c slabCounts) times(n int) slabCounts {
	for i := range c {
		c[i] *= n
	}
	return c
}

// rest is the memory count without the parts that rule-ends may change: the values of the fields, the memo
// and the input.
func (r ruleEndsReport) rest() uint64 {
	n := r.Used - r.Made - r.Kids
	for _, c := range r.Chunks {
		n -= c
	}
	return n
}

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

type slabCounts = [4]int

type report struct {
	Used, Made, Kids uint64
	Chunks           [4]uint64
	Live             int
	Taken            slabCounts
	Storage          string
	Memo             string
	Err              string
}

// observe runs a parse and returns its report.
func observe(parse func() error) report {
	var r report
	var storage valueimpl.StorageCounts
	sxirrt.ChunkBytes, sxirrt.Taken = [4]uint64{}, slabCounts{}
	sxirrt.EndHook = func(used, made, kids uint64, live int) {
		r.Used, r.Made, r.Kids, r.Chunks, r.Live = used, made, kids, sxirrt.ChunkBytes, live
	}
	sxirrt.SetMemoReport(&r.Memo)
	sxirrt.SetStorageReport(&storage)
	r.Err = fmt.Sprint(parse())
	sxirrt.SetStorageReport(nil)
	sxirrt.SetMemoReport(nil)
	sxirrt.EndHook = nil
	r.Taken, storage.SideRecords = sxirrt.Taken, 0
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

// ruleEndsMemoryLib returns a copy of the library whose parses call EndHook where they report the memo, and
// add to ChunkBytes the storage of the nodes, pointers, fields and side records that they count, and to Taken
// the numbers that they take from the chunks.
func ruleEndsMemoryLib(t *testing.T) string {
	t.Helper()
	patch := func(src, at, add string, want int) string {
		if n := strings.Count(src, at); n != want {
			t.Fatalf("the library has %q %d times, want %d", at, n, want)
		}
		return strings.ReplaceAll(src, at, at+add)
	}
	// The memory count takes the bytes of the node chunks from their number (Parser.takenBytes).
	const nodeCount, nodeBytes, nodeTake = "p.nodeChunks++", "uint64(nodeChunk>>p.ownShift) * nodeBytes", "p.nodeSlab = p.nodeSlab[1:]"
	files := 0
	lib := codegentest.LibCopyWith(t, func(name, src string) string {
		switch name {
		case "rule_end.go":
			// FinishText makes its node in its place in the chunk.
			files++
			src = patch(src, "\t\t"+nodeCount+"\n", "\t\tChunkBytes[0] += "+nodeBytes+"\n", 1)
			src = patch(src, "\t"+nodeTake+"\n", "\tTaken[0]++\n", 1)
		case "lib.go":
			files++
			for _, c := range []struct {
				kind         int
				count, bytes string // the statement that counts a chunk, and its bytes
				take         string
				places       int    // places that take a chunk, and that take from one
				n            string // the number that a place takes
				large        string // the size of an element, if a request too large for a chunk is counted by its size
			}{
				{0, nodeCount, nodeBytes, nodeTake, 6, "1", ""},
				{1, "p.memUsed += ptrChunk * ptrBytes", "ptrChunk * ptrBytes", "p.ptrSlab = p.ptrSlab[n:]", 1, "n", "ptrBytes"},
				{2, "p.memUsed += nodeChunk * fieldBytes", "nodeChunk * fieldBytes", "p.fieldSlab = p.fieldSlab[n:]", 1, "n", "fieldBytes"},
				{3, "p.memUsed += uint64(len(p.sideSlab)) * sideBytes", "uint64(len(p.sideSlab)) * sideBytes", "p.sideRecords++", 1, "1", ""},
			} {
				src = patch(src, "\t\t"+c.count+"\n", fmt.Sprintf("\t\tChunkBytes[%d] += %s\n", c.kind, c.bytes), c.places)
				src = patch(src, "\t"+c.take+"\n", fmt.Sprintf("\tTaken[%d] += %s\n", c.kind, c.n), c.places)
				if c.large != "" {
					src = patch(src, "\t\t\tp.memUsed += uint64(n) * "+c.large+"\n", fmt.Sprintf("\t\t\tChunkBytes[%d] += uint64(n) * %s\n\t\t\tTaken[%d] += n\n", c.kind, c.large, c.kind), 1)
				}
			}
		case "units.go":
			files++
			src = patch(src, "func (p *Parser) reportMemo(entries []string) {\n", `	if EndHook != nil && p.Control != nil {
		EndHook(p.Control.memoryUsed(), notePeak(&p.peaks.created, p.created)*ptrBytes, notePeak(&p.peaks.kids, p.KidStack)*ptrBytes, len(p.created))
	}
`, 1)
		}
		return src
	}, map[string]string{"zz_hooks.go": "package libgo\n\nvar EndHook func(used, made, kids uint64, live int)\n\nvar (\n\tChunkBytes [4]uint64\n\tTaken      [4]int\n)\n"})
	if files != 3 {
		t.Fatalf("the library has %d of the files lib.go, rule_end.go and units.go", files)
	}
	return lib
}

// TestRuleEndsMemory compares what parses with and without rule-ends count and keep: the memory count
// with rule-ends is at most the one without, and differs by what the record of the values made, the
// working stack and, for the lines of Operators Rules, the chunks count; the other storage of nodes and the
// memo are equal; and no value stays in the record, for one rule and for a thousand, in a parse, a
// Document's parse and its parse after an edit; and so for the lines, with one application and with a
// thousand. The ends of rules take the same nodes, pointers, fields and side records as the general end.
// The library's application makes the value of every operator that is not its text, with the storage of its
// captures, also where the action does not read it. The line's own end does not: it takes less by that
// storage where the action does not read the operator, and otherwise the same. The negative control is a
// parser whose ends, of rules or of lines, do not drop what their actions recorded.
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
	unread := map[[2]string]slabCounts{{"m1", "[2]"}: {2: 1, 3: 1}}
	lines := append(slices.Clone(droppingLines), [][2]string{{"m1", "[2]"}, {"m1", "+2"}, {"m1", "!"}, {"r1a", ",A"}, {"s1", "+a"}, {"g1", "+2"}, {"n1", "+2"}, {"e", "+1"}}...)
	t.Run("lines", func(t *testing.T) {
		t.Parallel()
		testRuleEndsMemory(t, codegentest.LineEnds, codegentest.LineEndsInputs, lines, droppingLines, unread, many, false)
	})
	// An operator without a value, for which the library makes an empty tuple; one whose value is the tuple
	// of a rule with a hidden name, which it copies; and one with two captures. It takes no pointers for any
	// operator: the captures are attached to the tuple that the operator's expression made. The operator
	// with "." is its text.
	droppingUnread := [][2]string{{"1", "."}}
	noValue := map[[2]string]slabCounts{{"1", "+2"}: {0: 1}, {"1", "#?"}: {0: 1}, {"1", "*a2"}: {2: 2, 3: 1}, {"1", "*ab2"}: {2: 2, 3: 1}}
	t.Run("unread operators", func(t *testing.T) {
		t.Parallel()
		items := slices.Concat(droppingUnread, [][2]string{{"1", "+2"}, {"1", "#?"}, {"1", "*a2"}, {"1", "*ab2"}})
		testRuleEndsMemory(t, codegentest.UnreadOperators, codegentest.UnreadOperatorsInputs, items, droppingUnread, noValue, many, false)
	})
}

// testRuleEndsMemory is TestRuleEndsMemory for the grammar src on inputs and on each item, a text and one that
// follows it once and many times. A parser whose ends drop nothing must keep more on those of dropping, and a
// parse must have an entry in its memo and record fewer values made if rules. With rule ends an
// input of items takes less from the chunks by the numbers of unread for each time that it repeats its item, and
// the same for an item that unread does not have; an example takes at most the same, and the same if rules.
func testRuleEndsMemory(t *testing.T, src string, examples []string, items, dropping [][2]string, unread map[[2]string]slabCounts, many int, rules bool) {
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
		} else {
			opts = withoutRuleEnds(opts)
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
	// fewer holds what the parse of an input does not take from the chunks with rule ends, where that is known.
	fewer := map[string]slabCounts{}
	for _, item := range items {
		inputs = append(inputs, item[0]+item[1], item[0]+strings.Repeat(item[1], many))
		fewer[item[0]+item[1]], fewer[item[0]+strings.Repeat(item[1], many)] = unread[item], unread[item].times(many)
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
			if a.Used > b.Used || a.rest() != b.rest() || rules && a.Chunks != b.Chunks {
				t.Errorf("%s: the memory is %d with rule ends (%d made, %d stack, %d chunks) and %d without (%d made, %d stack, %d chunks)", name, a.Used, a.Made, a.Kids, a.Chunks, b.Used, b.Made, b.Kids, b.Chunks)
			}
			if !a.Taken.atMost(b.Taken) || rules && a.Taken != b.Taken {
				t.Errorf("%s: %d nodes, pointers, fields and side records with rule ends and %d without", name, a.Taken, b.Taken)
			}
			// A Document's parse may take nodes of its own, and one after an edit reuses values.
			if n, ok := fewer[in]; ok && i == 0 {
				want := b.Taken
				for k := range want {
					want[k] -= n[k]
				}
				if a.Taken != want {
					t.Errorf("%s: %d nodes, pointers, fields and side records with rule ends and %d without, want %d less", name, a.Taken, b.Taken, n)
				}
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
