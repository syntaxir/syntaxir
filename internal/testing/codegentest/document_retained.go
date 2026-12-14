package codegentest

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/childexec"
)

// RunDocumentRetainedGo generates the Document parser of the grammar src with the start rule main,
// makes a Document of text, and parses it after each edit. An edit flips one character of text between
// two of its kinds (a and b, 1 and 2), at positions spread over the text, so the text stays valid. It
// returns the heap that the program keeps alive after each checkpoint (ascending counts of edits),
// measured after two collections with the latest result live: HeapAlloc, in bytes.
func RunDocumentRetainedGo(t *testing.T, src, text string, checkpoints []int) map[int]uint64 {
	t.Helper()
	g, err := parser.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	opts := documentSessionOptions
	opts.Package = "fixture"
	code, err := GenerateCode(t, g, opts)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	var cps strings.Builder
	for i, c := range checkpoints {
		if i > 0 {
			cps.WriteString(", ")
		}
		cps.WriteString(strconv.Itoa(c))
	}
	for name, content := range map[string]string{
		"go.mod":       GoMod("fixture"),
		"parser.go":    string(code),
		"main/main.go": strings.NewReplacer("TEXT", strconv.Quote(text), "CHECKPOINTS", cps.String()).Replace(documentRetainedGo),
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "run", "./main")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	heaps := map[int]uint64{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		var cp int
		var h uint64
		if _, err := fmt.Sscan(line, &cp, &h); err != nil {
			t.Fatalf("output %q: %v", line, err)
		}
		heaps[cp] = h
	}
	return heaps
}

// documentRetainedGo is the program of RunDocumentRetainedGo: it prints, for each checkpoint, the
// number of edits made and the heap alive after them.
const documentRetainedGo = `package main

import (
	"fmt"
	"runtime"

	p "fixture"
)

const text = TEXT

var checkpoints = []int{CHECKPOINTS}

// flip returns the other character of the kind of c that the edits use.
func flip(c byte) byte {
	switch c {
	case 'a':
		return 'b'
	case 'b':
		return 'a'
	case '1':
		return '2'
	}
	return '1'
}

func main() {
	b := []byte(text)
	var spots []int
	for i, c := range b {
		if c == 'a' || c == 'b' || c == '1' || c == '2' {
			spots = append(spots, i)
		}
	}
	d, err := p.NewDocument(text)
	if err != nil {
		panic(err)
	}
	node, err := d.Parse()
	if err != nil {
		panic(err)
	}
	edits := 0
	for _, cp := range checkpoints {
		for edits < cp {
			i := spots[(edits*7919)%len(spots)]
			b[i] = flip(b[i])
			if err := d.Edit(i, i+1, string(b[i])); err != nil {
				panic(err)
			}
			if node, err = d.Parse(); err != nil {
				panic(err)
			}
			edits++
		}
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		fmt.Println(cp, m.HeapAlloc)
		runtime.KeepAlive(node)
	}
}
`
