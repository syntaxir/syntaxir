package archtest

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestAffectedTestsCatalogInputs runs hack/affected-tests.sh on changes under docs/. A change of something that the
// catalog generator, internal/optcatalog, reads there affects go generate ("# generate"); a change that leaves all
// of it as it was does not.
func TestAffectedTestsCatalogInputs(t *testing.T) {
	needTools(t)
	for _, tool := range []string{"go", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	w := t.TempDir()
	env := append(scriptEnv(t, t.TempDir()), "GOFLAGS=-mod=mod", "GOWORK=off", "GOTOOLCHAIN=local")
	copyHackFile(t, w, "affected-tests.sh")
	write(t, filepath.Join(w, "go.mod"), "module syntaxir.dev/sxir\n\ngo 1.21\n", 0o644)
	write(t, filepath.Join(w, "cmd", "sxir", "main.go"), "package main\n\nfunc main() {}\n", 0o644)
	write(t, filepath.Join(w, "internal", "optcatalog", "c.go"), "package optcatalog\n", 0o644)

	const (
		record   = "docs/optimizations/logs/001-a.md"
		template = "docs/optimizations/logs/000-template.md"
		catalog  = "docs/optimizations/README.md"
		guide    = "docs/guide/code-generation.md"
		page     = "docs/optimizations/mechanisms/M010-a.md"
		former   = "docs/design/x/former.md"
		design   = "docs/design/plain.md"
		other    = "docs/optimizations/notes.md"
	)
	recordText := "# 001. A\n\n- **Status**: adopted\n- **Decides**: `a` adopted\n- **Mechanisms**: M010\n\nIntro.\n\n## Body\n\nText.\n"
	regionText := "# T\n\nBefore.\n\n<!-- generated:facts -->\nfact\n<!-- /generated:facts -->\n\nAfter.\n"
	formerText := "# Former\n\n<!-- former-mechanism R010: a reason -->\n\nText.\n"
	seed := map[string]string{record: recordText, template: recordText, catalog: regionText, guide: regionText,
		page: regionText, former: formerText, design: "# Plain\n\nText.\n", other: "notes\n"}
	for f, text := range seed {
		write(t, filepath.Join(w, f), text, 0o644)
	}
	mustRun(t, w, env, "git", "init", "-q", "-b", "main")
	mustRun(t, w, env, "git", "add", ".")
	mustRun(t, w, env, "git", "commit", "-q", "-m", "Seed")
	base := strings.TrimSpace(mustRun(t, w, env, "git", "rev-parse", "HEAD"))

	// edit replaces old by new in the seeded file; an empty old deletes the file, or creates it with new.
	type change struct {
		name, file, old, new string
		gen                  bool
	}
	cases := []change{
		{"record status", record, "Status**: adopted", "Status**: rejected", true},
		{"record decision", record, "`a` adopted", "`a` opt-in", true},
		{"record mechanisms", record, "M010", "M020", true},
		{"record title", record, "001. A", "001. B", true},
		{"record header prose", record, "Intro.", "Another intro.", false},
		{"record body", record, "Text.", "- **Decides**: `b` adopted", false},
		{"record added", "docs/optimizations/logs/002-b.md", "", recordText, true},
		{"record deleted", record, "", "", true},
		{"template", template, "`a` adopted", "`a` opt-in", false},
		{"not a record", "docs/optimizations/logs/index.md", "", "index\n", false},
		{"catalog region", catalog, "fact", "other fact", true},
		{"catalog prose", catalog, "After.", "Later.", false},
		{"catalog marker", catalog, "<!-- /generated:facts -->\n", "", true},
		{"catalog marker in prose", catalog, "Before.", "<!-- generated:none -->", true},
		{"guide region", guide, "fact", "other fact", true},
		{"guide prose", guide, "Before.", "Earlier.", false},
		{"mechanism facts", page, "fact", "other fact", true},
		{"mechanism prose", page, "After.", "Later.", false},
		{"mechanism deleted", page, "", "", true},
		{"former marker reason", former, "a reason", "another reason", true},
		{"former marker removed", former, "<!-- former-mechanism R010: a reason -->\n", "", true},
		{"former page title", former, "# Former", "# Renamed", true},
		{"former page prose", former, "Text.", "More.", false},
		{"former page deleted", former, "", "", true},
		{"marker added", design, "Text.", "<!-- former-mechanism G080: retired -->", true},
		{"design page", design, "# Plain", "# Another", false},
		{"design page added", "docs/design/new.md", "", "# New\n", false},
		{"other page", other, "notes", "more notes", false},
	}
	for _, c := range cases {
		mustRun(t, w, env, "git", "checkout", "-q", "--detach", base)
		f := filepath.Join(w, c.file)
		switch {
		case c.old != "":
			if !strings.Contains(seed[c.file], c.old) {
				t.Fatalf("%s: %q is not in the seed of %s", c.name, c.old, c.file)
			}
			write(t, f, strings.Replace(seed[c.file], c.old, c.new, 1), 0o644)
		case c.new != "":
			write(t, f, c.new, 0o644)
		default:
			if err := os.Remove(f); err != nil {
				t.Fatal(err)
			}
		}
		mustRun(t, w, env, "git", "add", "--", "docs")
		mustRun(t, w, env, "git", "commit", "-q", "-m", c.name)
		out := mustRun(t, w, env, "sh", "hack/affected-tests.sh", base, "HEAD")
		lines := strings.Split(out, "\n")
		if gen := slices.Contains(lines, "# generate"); gen != c.gen {
			t.Errorf("%s (%s): generate %v, want %v:\n%s", c.name, c.file, gen, c.gen, out)
		}
		if slices.Contains(lines, "# alpha") {
			t.Errorf("%s (%s): a change under docs/ affects alpha-parsers:\n%s", c.name, c.file, out)
		}
	}
}
