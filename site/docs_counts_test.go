package main

import (
	"bytes"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// linkedLineCountRe matches a link to a grammar followed by the number of its lines.
var linkedLineCountRe = regexp.MustCompile(`\]\(([^)\s]+\.sxir)\)\s+(?:is\s+)?(\d+)\s+lines`)

// TestDocumentedGrammarLineCounts checks the number of lines that a page gives for a grammar it links to.
func TestDocumentedGrammarLineCounts(t *testing.T) {
	counts := 0
	for _, rel := range exampleDocs(t) {
		page, err := os.ReadFile(filepath.Join("..", rel))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range linkedLineCountRe.FindAllStringSubmatch(string(page), -1) {
			counts++
			target := path.Join(path.Dir(rel), strings.Split(m[1], "#")[0])
			grammar, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(target)))
			if err != nil {
				t.Errorf("%s: %v", rel, err)
				continue
			}
			if lines := bytes.Count(grammar, []byte("\n")); strconv.Itoa(lines) != m[2] {
				t.Errorf("%s: says %s has %s lines; it has %d", rel, target, m[2], lines)
			}
		}
	}
	if counts == 0 {
		t.Error("no page gives the number of lines of a grammar")
	}
}
