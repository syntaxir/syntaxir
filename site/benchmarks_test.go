package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ornew/zerosite/sitegen"
	"github.com/syntaxir/bench/board"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/text"
)

// TestBenchPin requires the pin of the repository to be valid. The build checks that
// site/figures.json is the pinned commit's figures.json, which needs the commit.
func TestBenchPin(t *testing.T) {
	if _, err := readBenchPin(".."); err != nil {
		t.Fatal(err)
	}
}

// TestBenchFiguresQuoted requires every figure that README.md and docs/ quote to be the value of
// the figure in site/figures.json, and every quote to name a figure.
func TestBenchFiguresQuoted(t *testing.T) {
	figures, err := readBenchFigures("..")
	if err != nil {
		t.Fatal(err)
	}
	stale, err := staleFigures("..", figures)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range stale {
		t.Error(s)
	}
}

// TestStaleFigures checks the reports of staleFigures on a repository of its own.
func TestStaleFigures(t *testing.T) {
	repo := t.TempDir()
	put := func(path, text string) {
		full := filepath.Join(repo, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("README.md", "It takes <!-- fig:a -->1.00×<!-- /fig --> and <!-- fig:b -->old<!-- /fig -->.\n")
	put("docs/guide/x.md", "Same <!-- fig:a -->1.00×<!-- /fig -->, unknown <!-- fig:c -->1<!-- /fig -->.\n")
	put("docs/notes.txt", "<!-- fig:c -->ignored<!-- /fig -->\n")
	stale, err := staleFigures(repo, map[string]string{"a": "1.00×", "b": "0.5–0.7×"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`README.md: figure b quotes "old", but site/figures.json gives "0.5–0.7×"`,
		"docs/guide/x.md: figure c is not in site/figures.json",
	}
	if !slices.Equal(stale, want) {
		t.Errorf("stale figures:\n%s\nwant:\n%s", strings.Join(stale, "\n"), strings.Join(want, "\n"))
	}
}

// boardCommit is a board commit served by a test server: its files, the manifest that lists them,
// and the pin of it.
type boardCommit struct {
	files    map[string][]byte // every file but the manifest
	manifest []byte
	pin      benchPin
	// The measured commits that the manifest names.
	syntaxir, harness board.Commit
}

// newBoardCommit makes a board commit of the fixture with the manifest that the harness writes.
func newBoardCommit(t *testing.T) *boardCommit {
	t.Helper()
	data, err := os.ReadFile(boardFixture)
	if err != nil {
		t.Fatal(err)
	}
	b, err := board.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	c := &boardCommit{files: map[string][]byte{
		"board.json":          data,
		"RESULTS.md":          []byte("# Benchmark Results\n\n## Run\n\nSee [raw](results/go.txt).\n"),
		"figures.json":        []byte(`{"figures": {"a": "1.00×"}}` + "\n"),
		"results/go.txt":      []byte("raw\n"),
		"results/hostile.txt": []byte("raw hostile\n"),
	}}
	c.remanifest(t, b.Run.SyntaxIR, b.Run.Harness)
	return c
}

// remanifest writes the manifest of the files and pins it.
func (c *boardCommit) remanifest(t *testing.T, syntaxir, harness board.Commit) {
	t.Helper()
	dir := t.TempDir()
	for p, data := range c.files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c.syntaxir, c.harness = syntaxir, harness
	m, err := board.NewManifest(dir, syntaxir, harness)
	if err != nil {
		t.Fatal(err)
	}
	if c.manifest, err = board.Encode(m); err != nil {
		t.Fatal(err)
	}
	c.pin = benchPin{Repository: board.PinRepository, Commit: strings.Repeat("e", 40), ManifestSHA256: board.Digest(c.manifest)}
}

// declare rewrites the manifest to declare the sizes of the paths, and pins it, so that a test of
// the size limits needs no large data.
func (c *boardCommit) declare(t *testing.T, sizes map[string]int64) {
	t.Helper()
	m, err := board.DecodeManifest(c.manifest)
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range m.Files {
		if n, ok := sizes[f.Path]; ok {
			m.Files[i].Bytes = n
		}
	}
	if c.manifest, err = board.Encode(m); err != nil {
		t.Fatal(err)
	}
	c.pin.ManifestSHA256 = board.Digest(c.manifest)
}

// serve serves the commit's files and its manifest, and counts the requests of each path.
func (c *boardCommit) serve(t *testing.T) (string, map[string]int) {
	t.Helper()
	var mu sync.Mutex
	requests := map[string]int{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/commit/")
		mu.Lock()
		requests[p]++
		mu.Unlock()
		if p == board.ManifestName {
			w.Write(c.manifest)
			return
		}
		data, ok := c.files[p]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}))
	t.Cleanup(s.Close)
	return s.URL + "/commit/", requests
}

// TestFetchBoard requires the build to download the manifest and exactly the files it lists, and to
// return the board once every file matches.
func TestFetchBoard(t *testing.T) {
	c := newBoardCommit(t)
	// A file of the commit that the manifest does not list is never downloaded.
	c.files["unlisted.txt"] = []byte("served, but not in the manifest")
	base, requests := c.serve(t)
	dl, err := fetchBoard(c.pin, base)
	if err != nil {
		t.Fatal(err)
	}
	if string(dl.Results) != string(c.files["RESULTS.md"]) || string(dl.Figures) != string(c.files["figures.json"]) {
		t.Errorf("the downloaded files differ from the commit's")
	}
	if dl.Version.Commit != c.pin.Commit || dl.Version.Board == nil {
		t.Errorf("version %+v", dl.Version)
	}
	want := map[string]int{board.ManifestName: 1, "board.json": 1, "RESULTS.md": 1, "figures.json": 1, "results/go.txt": 1, "results/hostile.txt": 1}
	if !maps.Equal(requests, want) {
		t.Errorf("requests %v, want each listed file once and nothing else: %v", requests, want)
	}
}

// TestFetchBoardRefuses requires the build to fail, rather than draw unchecked data, on every
// mismatch with the pin or the manifest.
func TestFetchBoardRefuses(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		change     func(t *testing.T, c *boardCommit)
	}{
		{"a manifest that is not the pinned one", "pins", func(t *testing.T, c *boardCommit) {
			c.pin.ManifestSHA256 = strings.Repeat("0", 64)
		}},
		{"a file that is not the listed one", "sha256", func(t *testing.T, c *boardCommit) {
			c.files["results/go.txt"] = []byte("RAW\n")
		}},
		{"a file of another size", "exceeds", func(t *testing.T, c *boardCommit) {
			c.files["results/go.txt"] = []byte("raw, longer\n")
		}},
		{"a listed file that is missing", "HTTP 404", func(t *testing.T, c *boardCommit) {
			delete(c.files, "results/hostile.txt")
		}},
		{"an invalid manifest", "manifest", func(t *testing.T, c *boardCommit) {
			c.manifest = []byte(strings.Replace(string(c.manifest), `"path": "RESULTS.md"`, `"path": "../RESULTS.md"`, 1))
			c.pin.ManifestSHA256 = board.Digest(c.manifest)
		}},
		{"a board.json that does not validate", "board.json", func(t *testing.T, c *boardCommit) {
			c.files["board.json"] = []byte(strings.Replace(string(c.files["board.json"]), `"schema": 1`, `"schema": 2`, 1))
			c.remanifest(t, board.Commit{Repository: "https://github.com/syntaxir/syntaxir", Commit: "0123456789abcdef0123456789abcdef01234567"}, board.Commit{Repository: "https://github.com/syntaxir/bench", Commit: "89abcdef0123456789abcdef0123456789abcdef"})
		}},
		{"a file over the limit of one file", "results/go.txt has 67108865 bytes, more than the build downloads", func(t *testing.T, c *boardCommit) {
			c.declare(t, map[string]int64{"results/go.txt": boardFileLimit + 1})
		}},
		{"files over the limit of all files", "its files have", func(t *testing.T, c *boardCommit) {
			// Each within the limit of one file, together over the total.
			for i := 0; int64(len(c.files))*boardFileLimit <= boardTotalLimit; i++ {
				c.files[fmt.Sprintf("results/extra-%d.txt", i)] = []byte("x")
			}
			c.remanifest(t, c.syntaxir, c.harness)
			sizes := map[string]int64{}
			for p := range c.files {
				sizes[p] = boardFileLimit
			}
			c.declare(t, sizes)
		}},
		{"a rank for a framework that the board does not rank", "does not rank", func(t *testing.T, c *boardCommit) {
			var b board.Board
			if err := json.Unmarshal(c.files["board.json"], &b); err != nil {
				t.Fatal(err)
			}
			ranked := false
			for i := range b.Leaderboard {
				for j, r := range b.Leaderboard[i].Rows {
					if !ranked && strings.HasPrefix(r.Entrant, "pigeon/") {
						one := 1
						b.Leaderboard[i].Rows[j].Rank, b.Leaderboard[i].Rows[j].Unranked = &one, ""
						b.Leaderboard[i].Rows[j].VersusFastest = "fastest"
						ranked = true
					}
				}
			}
			if !ranked {
				t.Fatal("the fixture has no pigeon row")
			}
			data, err := board.Encode(&b)
			if err != nil {
				t.Fatal(err)
			}
			c.files["board.json"] = data
			c.remanifest(t, c.syntaxir, c.harness)
		}},
		{"a manifest of another capture", "manifest names", func(t *testing.T, c *boardCommit) {
			c.remanifest(t, board.Commit{Repository: "https://github.com/syntaxir/syntaxir", Commit: strings.Repeat("1", 40)}, board.Commit{Repository: "https://github.com/syntaxir/bench", Commit: "89abcdef0123456789abcdef0123456789abcdef"})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newBoardCommit(t)
			tc.change(t, c)
			base, requests := c.serve(t)
			_, err := fetchBoard(c.pin, base)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one that mentions %q", err, tc.want)
			}
			if strings.Contains(tc.name, "over the limit") && len(requests) != 1 {
				t.Errorf("requests %v: a manifest over the limits must be refused before any file is downloaded", requests)
			}
		})
	}
	c := newBoardCommit(t)
	if _, err := fetchBoard(c.pin, "http://127.0.0.1:1/"); err == nil || !strings.Contains(err.Error(), "-benchmarks=false") {
		t.Errorf("an unreachable commit: err = %v, want the offline hint", err)
	}
}

// TestRawURL requires the files of the pinned commit to come from GitHub's raw files of that commit.
func TestRawURL(t *testing.T) {
	p := benchPin{Repository: "https://github.com/syntaxir/bench", Commit: strings.Repeat("a", 40)}
	if got, want := rawURL(p), "https://raw.githubusercontent.com/syntaxir/bench/"+strings.Repeat("a", 40)+"/"; got != want {
		t.Errorf("rawURL = %s, want %s", got, want)
	}
}

func TestCheckFigures(t *testing.T) {
	repo := t.TempDir()
	os.MkdirAll(filepath.Join(repo, "site"), 0o755)
	figures := []byte(`{"figures": {"a": "1"}}`)
	os.WriteFile(filepath.Join(repo, "site", "figures.json"), figures, 0o644)
	pin := benchPin{Repository: board.PinRepository, Commit: strings.Repeat("a", 40)}
	if err := checkFigures(repo, pin, figures); err != nil {
		t.Errorf("the pinned figures: %v", err)
	}
	if err := checkFigures(repo, pin, []byte(`{"figures": {"a": "2"}}`)); err == nil || !strings.Contains(err.Error(), "pin") {
		t.Errorf("other figures: err = %v", err)
	}
}

func TestReadBenchPin(t *testing.T) {
	commit, digest := strings.Repeat("a", 40), strings.Repeat("b", 64)
	for _, tc := range []struct {
		name, pin string
		ok        bool
	}{
		{"valid", `{"repository": "https://github.com/syntaxir/bench", "commit": "` + commit + `", "manifestSHA256": "` + digest + `"}`, true},
		{"short commit", `{"repository": "https://github.com/syntaxir/bench", "commit": "aaaaaaa", "manifestSHA256": "` + digest + `"}`, false},
		{"another repository", `{"repository": "https://github.com/example/bench", "commit": "` + commit + `", "manifestSHA256": "` + digest + `"}`, false},
		{"a release pin", `{"repository": "https://github.com/syntaxir/bench", "tag": "results-v2", "resultsSHA256": "` + digest + `", "figuresSHA256": "` + digest + `"}`, false},
		{"unknown field", `{"repository": "https://github.com/syntaxir/bench", "commit": "` + commit + `", "manifestSHA256": "` + digest + `", "extra": 1}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			os.MkdirAll(filepath.Join(repo, "site"), 0o755)
			os.WriteFile(filepath.Join(repo, "site", "benchmarks.json"), []byte(tc.pin), 0o644)
			if _, err := readBenchPin(repo); (err == nil) != tc.ok {
				t.Errorf("readBenchPin: err = %v, want ok %v", err, tc.ok)
			}
		})
	}
}

func TestBenchmarksMarkdown(t *testing.T) {
	pin := benchPin{Repository: "https://github.com/syntaxir/bench", Commit: strings.Repeat("a", 40)}
	got := string(benchmarksMarkdown(pin, []byte("See [raw](results/results.txt), [doc](https://example.com/a.md) and [here](#run).\n")))
	want := "See [raw](https://github.com/syntaxir/bench/blob/" + strings.Repeat("a", 40) + "/results/results.txt), [doc](https://example.com/a.md) and [here](#run).\n"
	if got != want {
		t.Errorf("results page:\n%s\nwant:\n%s", got, want)
	}
}

func TestWithoutResultsSections(t *testing.T) {
	results := &Page{URL: "docs/benchmarks/"}
	problems := []string{
		"docs/guide/typescript/index.html: link ../../benchmarks/#generated-parser-size to a missing anchor",
		"docs/documentation-style/index.html: link ../benchmarks/#figures-quoted-elsewhere to a missing anchor",
		"docs/guide/typescript/index.html: link ../../performance/#gone to a missing anchor",
		"docs/guide/typescript/index.html: link to missing ../../benchmarks/",
	}
	got := withoutResultsSections(problems, results)
	if !slices.Equal(got, problems[2:]) {
		t.Errorf("kept:\n%s\nwant the last two", strings.Join(got, "\n"))
	}
}

// TestRenderBenchmarks requires the results page to carry the ids of the repository's documents,
// which the links of the documents to its sections name.
func TestRenderBenchmarks(t *testing.T) {
	pin := benchPin{Repository: "https://github.com/syntaxir/bench", Commit: strings.Repeat("a", 40)}
	results := "# Benchmark Results\n\n## Results\n\n### Typed Values (`ParseValue` of `sxir gen -types`)\n\n## Figures Quoted Elsewhere\n\nSee [raw](results/results.txt).\n"
	d, body, err := renderBenchmarks(pin, []byte(results))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"results", "typed-values-parsevalue-of-sxir-gen--types", "figures-quoted-elsewhere"} {
		if !strings.Contains(body, ` id="`+id+`"`) {
			t.Errorf("the page has no id %q:\n%s", id, body)
		}
	}
	if toc := d.TOC(2, 3); len(toc) != 3 || toc[1].Level != 3 {
		t.Errorf("table of contents %v, want the three sections", toc)
	}
	if !strings.Contains(body, `href="https://github.com/syntaxir/bench/blob/`+strings.Repeat("a", 40)+`/results/results.txt"`) {
		t.Errorf("the link to the raw results does not name the board commit:\n%s", body)
	}
	if !strings.Contains(body, `<p class="board-version-note">Board version <a href="https://github.com/syntaxir/bench/tree/`+strings.Repeat("a", 40)+`"><code>aaaaaaaaaaaa</code></a>`) {
		t.Errorf("the page does not state its board commit:\n%s", body)
	}
}

// TestWithoutResultsSectionsOfCheckLinks runs the output's link check on a small site, so that a
// change of the wording of its reports, which withoutResultsSections reads, fails here.
func TestWithoutResultsSectionsOfCheckLinks(t *testing.T) {
	out := t.TempDir()
	put := func(path, text string) {
		full := filepath.Join(out, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("docs/benchmarks/index.html", `<h1 id="benchmark-results">Benchmark Results</h1>`)
	put("docs/performance/index.html", `<h2 id="method">Method</h2>`)
	put("docs/guide/x/index.html", `<a href="../../benchmarks/#generated-parser-size">sizes</a> <a href="../../performance/#gone">gone</a> <a href="../../benchmarks/#benchmark-results">top</a>`)
	problems := checkLinks(out)
	if len(problems) != 2 {
		t.Fatalf("checkLinks = %q, want the two links to missing sections", problems)
	}
	got := withoutResultsSections(problems, &Page{URL: "docs/benchmarks/"})
	want := []string{"docs/guide/x/index.html: link ../../performance/#gone to a missing anchor"}
	if !slices.Equal(got, want) {
		t.Errorf("withoutResultsSections = %q, want %q", got, want)
	}
}

// TestBenchmarksAnchorsLinked reads the sections from the links of the pages' Markdown, not from
// the text around them.
func TestBenchmarksAnchorsLinked(t *testing.T) {
	src := []byte("See [sizes](../benchmarks.md#generated-parser-size), [top](benchmarks.md), [other](performance.md#run) and `benchmarks.md#not-a-link`.\n")
	doc := goldmark.New().Parser().Parse(text.NewReader(src))
	got := benchmarksAnchorsLinked([]*sitegen.Page{{Document: doc}, {}})
	if want := []string{"generated-parser-size"}; !slices.Equal(got, want) {
		t.Errorf("anchors %q, want %q", got, want)
	}
}
