package main

// The benchmark results of SyntaxIR are measured in the repository https://github.com/syntaxir/bench,
// which publishes every valid capture as one signed commit of its board branch: board.json (the
// data of the performance board), RESULTS.md (every measured row), figures.json (the figures that
// the documents of this repository quote), the raw result files and manifest.json, the SHA-256 and
// size of every other file of the commit (record 089, Decisions 9 and 11). site/benchmarks.json pins
// one board commit and the SHA-256 of its manifest, and site/figures.json copies the commit's
// figures.json; go run ./cmd/timed pin of the bench repository writes the pin, the figures and the
// quotes in one change.
//
// The build downloads the pinned manifest, checks it against the pinned digest, downloads exactly
// the files it lists and checks each against it, then draws the board's pages from board.json and
// renders RESULTS.md as the page of docs/benchmarks.md. A test checks every quoted figure
// (<!-- fig:NAME -->...<!-- /fig -->) against site/figures.json offline; the build checks that
// site/figures.json is the pinned figures.json. The format of every file and its validation are those
// of the package github.com/syntaxir/bench/board, which the harness writes them with.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ornew/zerosite/render"
	"github.com/ornew/zerosite/sitegen"
	"github.com/syntaxir/bench/board"
	"github.com/yuin/goldmark/ast"
)

// Repository paths of the benchmark results.
const (
	benchPinFile     = "site/benchmarks.json"
	benchFiguresFile = "site/figures.json"
	benchmarksSource = "docs/benchmarks.md" // the source path of the results page
)

// Limits of a board commit's download: one file, and all files together.
const (
	boardFileLimit  = int64(64 << 20)
	boardTotalLimit = int64(512 << 20)
	boardFetchers   = 8
)

// benchPin is the pin of site/benchmarks.json.
type benchPin = board.Pin

// readBenchPin reads the pin of repo.
func readBenchPin(repo string) (benchPin, error) {
	data, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(benchPinFile)))
	if err != nil {
		return benchPin{}, err
	}
	p, err := board.DecodePin(data)
	if err != nil {
		return benchPin{}, fmt.Errorf("%s: %w", benchPinFile, err)
	}
	return *p, nil
}

// rawURL returns the URL from which GitHub serves the files of the pinned commit.
func rawURL(p benchPin) string {
	return "https://raw.githubusercontent.com/" + strings.TrimPrefix(p.Repository, "https://github.com/") + "/" + p.Commit + "/"
}

// boardDownload is a verified board commit: the board version and the files the site reads.
type boardDownload struct {
	Version *boardVersion
	Results []byte // RESULTS.md
	Figures []byte // figures.json
}

// fetchBoard downloads the pinned board commit from base (the raw URL of the commit unless a test
// replaces it): the manifest, checked against the pinned digest and validated, then exactly the
// files it lists, each checked against it, and board.json decoded and validated.
func fetchBoard(pin benchPin, base string) (*boardDownload, error) {
	if base == "" {
		base = rawURL(pin)
	}
	u, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 2 * time.Minute}
	where := fmt.Sprintf("board commit %.12s of %s", pin.Commit, pin.Repository)
	get := func(p string, limit int64) ([]byte, error) {
		data, code, err := fetchAsset(client, u, p, limit)
		if err != nil {
			return nil, fmt.Errorf("%s: %w (build with -benchmarks=false to link to the board commit instead)", where, err)
		}
		if code != http.StatusOK {
			return nil, fmt.Errorf("%s has no %s (HTTP %d)", where, p, code)
		}
		return data, nil
	}
	data, err := get(board.ManifestName, boardFileLimit)
	if err != nil {
		return nil, err
	}
	if got := board.Digest(data); got != pin.ManifestSHA256 {
		return nil, fmt.Errorf("%s: %s has SHA-256 %s, but %s pins %s", where, board.ManifestName, got, benchPinFile, pin.ManifestSHA256)
	}
	m, err := board.DecodeManifest(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", where, err)
	}
	var total int64
	for _, f := range m.Files {
		if f.Bytes > boardFileLimit {
			return nil, fmt.Errorf("%s: %s has %d bytes, more than the build downloads (%d)", where, f.Path, f.Bytes, boardFileLimit)
		}
		total += f.Bytes
	}
	if total > boardTotalLimit {
		return nil, fmt.Errorf("%s: its files have %d bytes, more than the build downloads (%d)", where, total, boardTotalLimit)
	}
	files := make([][]byte, len(m.Files))
	errs := make([]error, len(m.Files))
	var wg sync.WaitGroup
	sem := make(chan struct{}, boardFetchers)
	for i, f := range m.Files {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			data, err := get(f.Path, f.Bytes)
			if err == nil {
				err = m.Check(f.Path, data)
				if err != nil {
					err = fmt.Errorf("%s: %w", where, err)
				}
			}
			files[i], errs[i] = data, err
		}()
	}
	wg.Wait()
	byPath := map[string][]byte{}
	for i, f := range m.Files {
		if errs[i] != nil {
			return nil, errs[i]
		}
		byPath[f.Path] = files[i]
	}
	b, err := board.Decode(byPath["board.json"])
	if err != nil {
		return nil, fmt.Errorf("%s: board.json: %w", where, err)
	}
	// The manifest and the board state the same capture.
	if b.Run.SyntaxIR != m.SyntaxIR || b.Run.Harness != m.Harness {
		return nil, fmt.Errorf("%s: board.json measures SyntaxIR %s with harness %s, but the manifest names %s and %s", where, b.Run.SyntaxIR.Commit, b.Run.Harness.Commit, m.SyntaxIR.Commit, m.Harness.Commit)
	}
	return &boardDownload{
		Version: &boardVersion{Repository: pin.Repository, Commit: pin.Commit, ManifestSHA256: pin.ManifestSHA256, Board: b},
		Results: byPath["RESULTS.md"],
		Figures: byPath["figures.json"],
	}, nil
}

// checkFigures requires site/figures.json of repo to be the pinned commit's figures.json.
func checkFigures(repo string, pin benchPin, figures []byte) error {
	data, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(benchFiguresFile)))
	if err != nil {
		return err
	}
	if !bytes.Equal(data, figures) {
		return fmt.Errorf("%s is not figures.json of board commit %.12s (SHA-256 %s, want %s): write both with go run ./cmd/timed pin of %s", benchFiguresFile, pin.Commit, board.Digest(data), board.Digest(figures), pin.Repository)
	}
	return nil
}

// benchmarksMarkdown returns the Markdown of the results page from the board commit's RESULTS.md,
// whose relative links name files of the board commit.
func benchmarksMarkdown(pin benchPin, results []byte) []byte {
	base := pin.Repository + "/blob/" + pin.Commit + "/"
	return markdownLink.ReplaceAllFunc(results, func(m []byte) []byte {
		target := string(markdownLink.FindSubmatch(m)[1])
		if strings.Contains(target, "://") || strings.HasPrefix(target, "#") || strings.HasPrefix(target, "/") || strings.HasPrefix(target, "mailto:") {
			return m
		}
		return []byte("](" + base + target + ")")
	})
}

// markdownLink matches the target of an inline Markdown link.
var markdownLink = regexp.MustCompile(`\]\(([^)\s]+)\)`)

// figureMarker matches a quoted figure of a document.
var figureMarker = regexp.MustCompile(`<!-- fig:([a-z0-9-]+) -->(.*?)<!-- /fig -->`)

// readBenchFigures returns the figures of site/figures.json.
func readBenchFigures(repo string) (map[string]string, error) {
	data, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(benchFiguresFile)))
	if err != nil {
		return nil, err
	}
	var f struct {
		Figures map[string]string `json:"figures"`
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&f); err != nil {
		return nil, fmt.Errorf("%s: %w", benchFiguresFile, err)
	}
	if len(f.Figures) == 0 {
		return nil, fmt.Errorf("%s lists no figures", benchFiguresFile)
	}
	return f.Figures, nil
}

// staleFigures returns, for each document of repo that quotes figures (README.md and the Markdown
// files of docs/), the quotes whose text is not the value of their figure in figures, or that name
// no figure.
func staleFigures(repo string, figures map[string]string) ([]string, error) {
	docs := []string{"README.md"}
	err := filepath.WalkDir(filepath.Join(repo, "docs"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".md") {
			rel, _ := filepath.Rel(repo, path)
			docs = append(docs, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	var stale []string
	for _, doc := range docs {
		data, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(doc)))
		if err != nil {
			return nil, err
		}
		for _, m := range figureMarker.FindAllStringSubmatch(string(data), -1) {
			want, ok := figures[m[1]]
			switch {
			case !ok:
				stale = append(stale, fmt.Sprintf("%s: figure %s is not in %s", doc, m[1], benchFiguresFile))
			case m[2] != want:
				stale = append(stale, fmt.Sprintf("%s: figure %s quotes %q, but %s gives %q", doc, m[1], m[2], benchFiguresFile, want))
			}
		}
	}
	return stale, nil
}

// addBenchmarks adds the board's two pages and renders, as the page of docs/benchmarks.md, the
// RESULTS.md of the pinned board commit, when the build renders the benchmarks. Without them
// (-benchmarks=false), the board's pages draw their frames with a link to the pinned commit, and
// docs/benchmarks.md shows its own text, which names the bench repository and the pin: the sections
// of the results are then unknown, so that build checks no link to a section of the results page
// (here for the links of the sources, and in withoutResultsSections for those of the output), and
// the build that renders the results checks them all.
func (s *Site) addBenchmarks(ctx *sitegen.Context, mapped map[*sitegen.Page]*Page) error {
	pin, err := readBenchPin(s.cfg.Repo)
	if s.cfg.benchPin != nil {
		pin, err = *s.cfg.benchPin, nil
	}
	if err != nil {
		return err
	}
	var q *sitegen.Page
	for _, page := range ctx.Pages {
		if page.Source == benchmarksSource {
			q = page
		}
	}
	if q == nil {
		return fmt.Errorf("%s is not a page of the site", benchmarksSource)
	}
	if !s.cfg.Benchmarks {
		for _, a := range benchmarksAnchorsLinked(ctx.Pages) {
			q.Anchors[a] = true
		}
		return s.addBoardPages(ctx, mapped, pin, nil)
	}
	dl, err := fetchBoard(pin, s.cfg.benchURL)
	if err != nil {
		return err
	}
	if err := checkFigures(s.cfg.Repo, pin, dl.Figures); err != nil {
		return err
	}
	d, body, err := renderBenchmarks(pin, dl.Results)
	if err != nil {
		return err
	}
	p := mapped[q]
	p.TOC = d.TOC(2, 3)
	p.SourceURL = pin.Repository + "/blob/" + pin.Commit + "/RESULTS.md"
	q.RenderedHTML = []byte(body)
	q.Headings = nil
	for _, h := range d.Headings {
		q.Headings = append(q.Headings, sitegen.Heading{ID: h.ID, Title: h.Text, Level: h.Level})
	}
	q.Anchors = map[string]bool{}
	for _, m := range generatedAnchor.FindAllStringSubmatch(body, -1) {
		q.Anchors[html.UnescapeString(m[1])] = true
	}
	return s.addBoardPages(ctx, mapped, pin, dl.Version)
}

// renderBenchmarks renders the results page from the board commit's RESULTS.md with the Markdown
// options of site/config.json, so that the page gets the heading ids, alerts, heading links and
// formulas of a document of the repository. A note under the title names the board commit, as the
// board's Run section does, and links to the board (record 089, Decision 12).
func renderBenchmarks(pin benchPin, results []byte) (*render.Document, string, error) {
	d := render.Parse(benchmarksMarkdown(pin, results), render.Options{RawHTML: true, AlignAttributes: true, Alerts: true, HeadingLinks: true, Math: true})
	body, err := d.Render(nil)
	if err != nil {
		return nil, "", fmt.Errorf("RESULTS.md of board commit %.12s: %w", pin.Commit, err)
	}
	note := fmt.Sprintf(`<p class="board-version-note">Board version <a href="%s/tree/%s"><code>%.12s</code></a> of syntaxir/bench, the capture that the <a href="../../board/">performance board</a> draws.</p>`, html.EscapeString(pin.Repository), pin.Commit, pin.Commit)
	if i := strings.Index(body, "</h1>"); i >= 0 {
		body = body[:i+5] + "\n" + note + body[i+5:]
	} else {
		body = note + "\n" + body
	}
	return d, body, nil
}

// generatedAnchor matches the id of an element of rendered HTML, as sitegen finds the anchors of a
// generated page.
var generatedAnchor = regexp.MustCompile(`(?:^|[\s<])id="([^"]+)"`)

// benchmarksAnchorLink matches a link to a section of the results page.
var benchmarksAnchorLink = regexp.MustCompile(`(?:^|/)benchmarks\.md#(.+)$`)

// benchmarksAnchorsLinked returns the sections of the results page that the links of the pages'
// Markdown, the links that the site checks, name.
func benchmarksAnchorsLinked(pages []*sitegen.Page) []string {
	var anchors []string
	for _, page := range pages {
		if page.Document == nil {
			continue
		}
		ast.Walk(page.Document, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
			if l, ok := n.(*ast.Link); ok && entering {
				if m := benchmarksAnchorLink.FindStringSubmatch(string(l.Destination)); m != nil {
					anchors = append(anchors, m[1])
				}
			}
			return ast.WalkContinue, nil
		})
	}
	return anchors
}

// missingAnchor matches the report of the output's link check for a link to a missing section.
var missingAnchor = regexp.MustCompile(`^(\S+): link (\S+)#\S* to a missing anchor$`)

// withoutResultsSections drops, from the problems of the output's link check, the links to a
// section of the results page, which a build without the board data cannot check.
func withoutResultsSections(problems []string, results *Page) []string {
	if results == nil {
		return problems
	}
	page := results.URL + "index.html"
	var kept []string
	for _, p := range problems {
		if m := missingAnchor.FindStringSubmatch(p); m != nil {
			target := m[2]
			if target == "" || strings.HasSuffix(target, "/") {
				target += "index.html"
			}
			if path.Join(path.Dir(m[1]), target) == page {
				continue
			}
		}
		kept = append(kept, p)
	}
	return kept
}
