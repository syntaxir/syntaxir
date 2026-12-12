package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestLintCookbookExpectedOutput runs the commands of the Expected Output section of the recipe of
// linear rewrites on the grammars that the recipe saves under the names in their first lines, and
// checks that the output is the one the recipe prints, the class and the derived budget included,
// so that a change of the classification or of the budget cannot leave the recipe stale.
func TestLintCookbookExpectedOutput(t *testing.T) {
	data, err := os.ReadFile("../../docs/cookbook/linear-rewrites.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	grammars := map[string]string{}
	for _, m := range regexp.MustCompile("(?s)```sxir\n(// ([^\n]+\\.sxir)\n.*?)```").FindAllStringSubmatch(doc, -1) {
		grammars[m[2]] = m[1] // the file keeps its first line, which the positions of the output count
	}
	_, section, ok := strings.Cut(doc, "\n## Expected Output\n")
	if !ok {
		t.Fatal("the recipe has no Expected Output section")
	}
	m := regexp.MustCompile("(?s)```bash\n(.*?)```\n+```text\n(.*?)```").FindStringSubmatch(section)
	if m == nil {
		t.Fatal("the Expected Output section has no command block followed by an output block")
	}
	dir := t.TempDir()
	var got strings.Builder
	commands := 0
	for _, line := range strings.Split(strings.TrimSpace(m[1]), "\n") {
		args := strings.Fields(line)
		if len(args) < 4 || args[0] != "sxir" || args[1] != "lint" || args[2] != "-g" {
			t.Fatalf("unexpected command %q", line)
		}
		src, ok := grammars[args[3]]
		if !ok {
			t.Fatalf("the recipe saves no grammar under %q", args[3])
		}
		path := filepath.Join(dir, args[3])
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		args[3] = path
		out, _ := runCLI(t, "", args[1:]...) // a super-linear finding makes lint fail; the output is what counts
		got.WriteString(strings.ReplaceAll(out, dir+string(filepath.Separator), ""))
		commands++
	}
	if commands == 0 {
		t.Fatal("the Expected Output section runs no command")
	}
	if want := m[2]; got.String() != want {
		t.Errorf("the recipe's expected output is stale:\n got:\n%s\nwant:\n%s", got.String(), want)
	}
}
