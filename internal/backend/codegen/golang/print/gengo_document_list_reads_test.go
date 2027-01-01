package print_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/listreads"
)

// TestDocumentListReads checks the work of a read of a list in a parse of the Document of a generated parser
// (package listreads): Parse, and ParseValue of a parser with typed results. It runs with the library as it is, and
// with one that builds every long list as chunks, the form in which a Document can keep the list of a repetition. In
// that form a cast that examines every element also has to read them all from one descent into the list.
func TestDocumentListReads(t *testing.T) {
	goBin := skipRunsGoBin(t)
	codegentest.OneMode(t, func(t *testing.T) {
		for _, chunked := range []bool{false, true} {
			problems, report := generatedListReads(t, goBin, chunked, nil)
			for _, p := range problems {
				t.Errorf("lists built as chunks %t: %s", chunked, p)
			}
			t.Logf("lists built as chunks %t:\n%s", chunked, strings.Join(report, "\n"))
		}
	})
}

// listReadProbes make the library count the elements that it places, those that a copy of a list writes, and the
// descents that it makes from the root of a list built as chunks to read an element.
var listReadProbes = map[string][][2]string{
	"lib.go": {{"	return valueimpl.Shift(x, d, p.blankNode)\n", "	ListReadPlaced++\n	return valueimpl.Shift(x, d, p.blankNode)\n"}},
	"action_value.go": {
		{"	e, ed := D(l.list).Elem(i)\n", "	if D(l.list).Chunked() != nil {\n		ListReadChunked++\n	}\n	e, ed := D(l.list).Elem(i)\n"},
		{"		r.cur = D(r.list.list).Cursor()\n", "		if D(r.list.list).Chunked() != nil {\n			ListReadChunked++\n		}\n		r.cur = D(r.list.list).Cursor()\n"},
	},
}

// chunkedLists makes the library build every long list as chunks.
var chunkedLists = [2]string{"	*D(n) = valueimpl.NewElems(kind, start, end, children, flags)\n",
	"	if len(children) >= 500 {\n		*D(n) = valueimpl.NewData(kind, start, end, flags)\n		D(n).SetChunked(valueimpl.NewChunked(children))\n	} else {\n		*D(n) = valueimpl.NewElems(kind, start, end, children, flags)\n	}\n"}

// generatedListReads returns the problems and the report of the reads of generated parsers. Their library builds
// every long list as chunks if chunked is set, and has the edit mutate applied to the source of each file, if it is
// not nil.
func generatedListReads(t *testing.T, goBin string, chunked bool, mutate func(name, src string) string) (problems, report []string) {
	t.Helper()
	lib := codegentest.LibCopyWith(t, func(name, src string) string {
		for _, e := range listReadProbes[name] {
			if strings.Count(src, e[0]) != 1 {
				t.Fatalf("%q occurs %d times in %s, want 1", e[0], strings.Count(src, e[0]), name)
			}
			src = strings.Replace(src, e[0], e[1], 1)
		}
		if chunked && name == "lib.go" {
			if strings.Count(src, chunkedLists[0]) != 2 {
				t.Fatalf("%q occurs %d times in %s, want 2", chunkedLists[0], strings.Count(src, chunkedLists[0]), name)
			}
			src = strings.ReplaceAll(src, chunkedLists[0], chunkedLists[1])
		}
		if mutate != nil {
			src = mutate(name, src)
		}
		return src
	}, map[string]string{"list_read_probe.go": "package libgo\n\nvar ListReadPlaced, ListReadChunked int\n"})
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("listreads", lib))
	var imports, entries strings.Builder
	type problemsOf func(string, func(listreads.Edit, int, int) [2]listreads.Row) (problems, report []string)
	type entry struct {
		name  string
		typed bool
		check problemsOf
	}
	var names []entry
	reads := listreads.Reads()
	single := len(reads)
	if chunked {
		reads = append(reads, listreads.WholeCasts()...)
	}
	for i, c := range reads {
		check := problemsOf(listreads.Problems)
		if i >= single {
			check = listreads.DescentProblems
		}
		for _, typed := range []bool{false, true} {
			g, err := parseTest(c.Src)
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			pkg, parse, form := fmt.Sprintf("n%d", i), "Parse", "nodes"
			if typed {
				pkg, parse, form = fmt.Sprintf("t%d", i), "ParseValue", "typed"
			}
			codegentest.GeneratePackageIn(t, dir, "listreads", pkg, g, common.GenOptions{Start: "main", Types: typed, Document: true})
			fmt.Fprintf(&imports, "\t%s \"listreads/%[1]s\"\n", pkg)
			fmt.Fprintf(&entries, `	func(text string) (func(int, int, string) error, func() (any, error), func(string) (any, error)) {
		d, err := %[1]s.NewDocument(text)
		if err != nil {
			panic(err)
		}
		return func(s, e int, x string) error { return d.Edit(s, e, x) }, func() (any, error) { return d.%[2]s() }, func(s string) (any, error) { return %[1]s.%[2]s(s) }
	},
`, pkg, parse)
			names = append(names, entry{c.Name + ", " + form, typed, check})
		}
	}
	type job struct {
		Entry int
		Text  string
		Edit  [2]int
		With  string
		Typed bool
	}
	var jobs []job
	for i, x := range names {
		x.check(x.name, func(e listreads.Edit, n, reads int) (rows [2]listreads.Row) {
			start, end := e.Span(0, n)
			jobs = append(jobs, job{Entry: i, Text: listreads.Text(n, reads), Edit: [2]int{start, end}, With: e.Text, Typed: x.typed})
			return rows
		})
	}
	data, err := json.Marshal(jobs)
	if err != nil {
		t.Fatal(err)
	}
	write("jobs.json", string(data))
	write("main.go", `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"

`+imports.String()+`	lib "syntaxir.dev/sxir/pkg/runtime/libgo"
)

var entries = []func(text string) (edit func(int, int, string) error, parse func() (any, error), fresh func(string) (any, error)){
`+entries.String()+`}

type row struct {
	Placed, Bytes, Chunked int
	Result                 string
}

func main() {
	data, err := os.ReadFile("jobs.json")
	check(err)
	var jobs []struct {
		Entry int
		Text  string
		Edit  [2]int
		With  string
		Typed bool
	}
	check(json.Unmarshal(data, &jobs))
	var out [][2]row
	for _, j := range jobs {
		edit, parse, fresh := entries[j.Entry](j.Text)
		_, err := parse()
		check(err)
		var rows [2]row
		text := j.Text
		for k := range rows {
			check(edit(j.Edit[0], j.Edit[1], j.With))
			text = text[:j.Edit[0]] + j.With + text[j.Edit[1]:]
			lib.ListReadPlaced, lib.ListReadChunked = 0, 0
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			v, err := parse()
			runtime.ReadMemStats(&after)
			check(err)
			rows[k] = row{Placed: lib.ListReadPlaced, Chunked: lib.ListReadChunked, Bytes: int(after.TotalAlloc - before.TotalAlloc)}
			want, err := fresh(text)
			check(err)
			// The typed result of a Document is a view, whose form differs from that of a value of ParseValue.
			if !j.Typed {
				rows[k].Result = asJSON(v)
				if w := asJSON(want); rows[k].Result != w {
					panic(fmt.Sprintf("entry %d: the Document gives %s, a parse from scratch %s", j.Entry, rows[k].Result, w))
				}
			}
		}
		out = append(out, rows)
	}
	check(json.NewEncoder(os.Stdout).Encode(out))
}

func asJSON(v any) string {
	b, err := json.Marshal(v)
	check(err)
	return string(b)
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}
`)
	cmd := childexec.Command(goBin, "run", codegentest.WitnessTags, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("go run: %v\n%s", err, stderr.String())
	}
	var rows [][2]listreads.Row
	if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
		t.Fatalf("%v\n%s", err, stdout.String())
	}
	next := 0
	for _, x := range names {
		chunks := 0
		p, r := x.check(x.name, func(listreads.Edit, int, int) [2]listreads.Row {
			next++
			for _, row := range rows[next-1] {
				chunks += row.Chunked
			}
			return rows[next-1]
		})
		// A cast to []_ reads no element. The other reads have to meet chunks where the library builds them, and in every
		// library where the rule that reads the list resumes the run that builds it. The list of another rule that an
		// edit only moves keeps the form in which the first parse made it.
		resumed := strings.HasSuffix(strings.Split(x.name, ", ")[0], "/own list")
		if opens := !strings.HasPrefix(x.name, "cast to []_/"); !opens && chunks != 0 || opens && (chunked || resumed) && chunks == 0 {
			p = append(p, fmt.Sprintf("%s: %d descents into a list built as chunks", x.name, chunks))
		}
		problems, report = append(problems, p...), append(report, r...)
	}
	return problems, report
}
