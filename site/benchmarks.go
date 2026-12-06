package main

// The benchmark results of SyntaxIR are measured in the repository https://github.com/syntaxir/bench,
// which publishes every valid capture as one signed commit of its board branch: board.json (the
// data of the performance board, its single source), figures.json (the figures that the documents
// of this repository quote, generated from board.json), the raw result files and manifest.json, the
// SHA-256 and size of every other file of the commit (record 089, Decisions 9 and 11). site/benchmarks.json pins
// one board commit and the SHA-256 of its manifest, and site/figures.json copies the commit's
// figures.json; go run ./cmd/timed pin of the bench repository writes the pin, the figures and the
// quotes in one change.
//
// The build downloads the pinned manifest, checks it against the pinned digest, downloads exactly
// the files it lists and checks each against it, then draws the board's pages from board.json.
// docs/benchmarks.md is an ordinary document that links to the board and the board commit. A test checks every quoted figure
// (<!-- fig:NAME -->...<!-- /fig -->) against site/figures.json offline; the build checks that
// site/figures.json is the pinned figures.json. The format of every file and its validation are those
// of the package github.com/syntaxir/bench/board, which the harness writes them with.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ornew/zerosite/sitegen"
	"github.com/syntaxir/bench/board"
)

// Repository paths of the benchmark results.
const (
	benchPinFile     = "site/benchmarks.json"
	benchFiguresFile = "site/figures.json"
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

// addBenchmarks adds the board's two pages. When the build draws the board (-benchmarks, the
// default), it downloads the pinned board commit, checks site/figures.json against the commit's
// figures.json and draws the pages from its board.json; without the network (-benchmarks=false),
// the pages draw their frames with a link to the pinned commit.
func (s *Site) addBenchmarks(ctx *sitegen.Context, mapped map[*sitegen.Page]*Page) error {
	pin, err := readBenchPin(s.cfg.Repo)
	if s.cfg.benchPin != nil {
		pin, err = *s.cfg.benchPin, nil
	}
	if err != nil {
		return err
	}
	if !s.cfg.Benchmarks {
		return s.addBoardPages(ctx, mapped, pin, nil)
	}
	dl, err := fetchBoard(pin, s.cfg.benchURL)
	if err != nil {
		return err
	}
	if err := checkFigures(s.cfg.Repo, pin, dl.Figures); err != nil {
		return err
	}
	return s.addBoardPages(ctx, mapped, pin, dl.Version)
}
