// Command typed-census takes the two stage-0 censuses of design record 102 on the witnesses of its typed
// lowering (docs/performance.md, "Typed Lowering Censuses"):
//
//	go run ./bench/typed-census [-workloads LIST] [-rules] [-o FILE] [-work DIR]
//
// For each workload it generates the Go parser of the grammar with -types and observability, builds
// the program internal/bench/typedcensus for it, and runs it on the workload's inputs.
//
// The census of boundary crossings classifies each rule of the typed table by the function that the
// generated parser prints for it: a memo door (its call goes through CallMemo), a framed body (the
// row of the typed table has a Body) or an Operators Rule (the row has an OperatorsRule). A rule that
// is none of these is flat. The program counts the calls of each rule in the rule profile of an
// observed ParseValue (Entered); the census gives, per workload, the calls of the rules of each class
// over all rule calls. The profile names rules, so a rule and its value-free twin, which share a name,
// count together, in the class of either that is not flat.
//
// The census of dead values counts the typed values that a ParseValue builds, the objects of struct
// and node types that it takes from its result storage, and those that its result reaches (package
// internal/bench/valuecount); dead = built − reached. Built values are read from the generated
// parser's result storage, which the command makes reachable by a hook added to a copy of the
// generated parser: the parser itself is unchanged.
//
// Inputs that ParseValue rejects count nothing and are reported. The command is a heavy job: run it
// through the queue.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/bench/inputs"
	"syntaxir.dev/sxir/internal/bench/probe"
	"syntaxir.dev/sxir/internal/driver"
	gensrc "syntaxir.dev/sxir/internal/driver/generate"
	"syntaxir.dev/sxir/internal/driver/result"
	"syntaxir.dev/sxir/pkg/grammar"
)

// censusModule is the import path of the generated package that internal/bench/typedcensus imports.
const censusModule = "syntaxir.dev/sxir/internal/bench/typedcensus/gen"

// A workload is a grammar with its inputs: the benchmark input of a bench workload, or the sample
// inputs of a corpus grammar (the .txt files beside it).
type workload struct {
	name, grammar string
	input         func() string // nil: the samples
}

var workloads = []workload{
	{"json", "testdata/grammars/json/json.sxir", func() string { return inputs.JSONInput(256 << 10) }},
	{"csv", "testdata/grammars/csv/csv.sxir", func() string { return inputs.CSVInput(5000) }},
	{"xml", "testdata/grammars/xml/xml.sxir", func() string { return inputs.XMLInput(256 << 10) }},
	{"calc", "examples/calculator/calc.sxir", func() string { return inputs.ArithInput(20000) }},
	{"calclr", "examples/calculator/calc_lr.sxir", func() string { return inputs.ArithInput(20000) }},
	{"minilang", "examples/minilang/minilang.sxir", func() string { return inputs.MinilangInput(300, 0) }},
	{"golang", "testdata/grammars/golang/golang.sxir", nil},
	{"cel", "testdata/grammars/cel/cel.sxir", nil},
	{"cue", "testdata/grammars/cue/cue.sxir", nil},
	{"duckdb", "testdata/grammars/duckdb/duckdb.sxir", nil},
	{"python", "testdata/grammars/python/python.sxir", nil},
	{"typescript", "testdata/grammars/typescript/typescript.sxir", nil},
	{"yaml", "testdata/grammars/yaml/yaml.sxir", nil},
}

// The classes of the rules of the typed table. A crossing is a call of a rule of a class other than flat.
const (
	classFlat      = "flat"
	classDoor      = "memo door"
	classFramed    = "framed body"
	classOperators = "operators rule"
)

// classOrder ranks the classes: a name whose rules have several classes takes the highest. The row of
// an Operators Rule also has a Body, which runs the rule through the library, so Operators Rule ranks
// above framed body.
var classOrder = []string{classFlat, classDoor, classFramed, classOperators}

// A Row is the censuses of one workload.
type Row struct {
	Workload string `json:"workload"`
	Inputs   int    `json:"inputs"`
	Rejected int    `json:"rejected"`
	// Calls are the rule calls of the inputs by class of the rule, Total their sum.
	Calls map[string]int `json:"calls"`
	Total int            `json:"total"`
	// MemoHits are the hits of the memo doors.
	MemoHits int   `json:"memo_hits"`
	Built    int64 `json:"built"`
	Reached  int64 `json:"reached"`
	// Rules gives the calls and the class of each rule, with -rules.
	Rules []RuleRow `json:"rules,omitempty"`
}

// A RuleRow is the calls of one rule.
type RuleRow struct {
	Rule     string `json:"rule"`
	Class    string `json:"class"`
	Entered  int    `json:"entered"`
	MemoHits int    `json:"memo_hits"`
}

// Crossings are the calls of rules that are not flat.
func (r Row) Crossings() int { return r.Total - r.Calls[classFlat] }

func run() error {
	names := flag.String("workloads", workloadNames(), "the workloads, comma-separated")
	rules := flag.Bool("rules", false, "also give the calls of each rule")
	out := flag.String("o", "", "a file for the rows as JSON")
	work := flag.String("work", "", "the directory for the parsers and programs (default: a temporary one, removed after)")
	flag.Parse()
	if flag.NArg() != 0 {
		return errors.New("usage: typed-census [flags]")
	}
	root, err := repoRoot()
	if err != nil {
		return err
	}
	var chosen []workload
	for _, name := range strings.Split(*names, ",") {
		i := slices.IndexFunc(workloads, func(w workload) bool { return w.name == name })
		if i < 0 {
			return fmt.Errorf("-workloads: no workload %q (%s)", name, workloadNames())
		}
		chosen = append(chosen, workloads[i])
	}
	dir := *work
	if dir == "" {
		if dir, err = os.MkdirTemp("", "typed-census-"); err != nil {
			return err
		}
		defer os.RemoveAll(dir)
	}
	var rows []Row
	fmt.Printf("%-10s %6s %8s %11s %7s %11s %11s %11s %9s %10s %10s %6s\n", "workload", "inputs", "rejected", "calls",
		"cross%", classDoor, classFramed, classOperators, "memo-hits", "built", "dead", "dead%")
	for _, w := range chosen {
		r, err := census(root, filepath.Join(dir, w.name), w, *rules)
		if err != nil {
			return fmt.Errorf("%s: %w", w.name, err)
		}
		rows = append(rows, r)
		dead := r.Built - r.Reached
		fmt.Printf("%-10s %6d %8d %11d %6.1f%% %11d %11d %11d %9d %10d %10d %5.1f%%\n", r.Workload, r.Inputs, r.Rejected, r.Total,
			pct(int64(r.Crossings()), int64(r.Total)), r.Calls[classDoor], r.Calls[classFramed], r.Calls[classOperators], r.MemoHits,
			r.Built, dead, pct(dead, r.Built))
		for _, rr := range r.Rules {
			fmt.Printf("    %-32s %-15s %11d %9d\n", rr.Rule, rr.Class, rr.Entered, rr.MemoHits)
		}
	}
	if *out != "" {
		data, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(*out, append(data, '\n'), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func pct(a, b int64) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}

// census generates the parser of w, builds the program internal/bench/typedcensus for it under dir,
// and runs it on the inputs of w.
func census(root, dir string, w workload, perRule bool) (Row, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Row{}, err
	}
	paths, err := inputPaths(root, dir, w)
	if err != nil {
		return Row{}, err
	}
	files, err := generate(root, w)
	if err != nil {
		return Row{}, err
	}
	classes, files, err := prepare(files)
	if err != nil {
		return Row{}, err
	}
	bin, err := build(root, dir, files)
	if err != nil {
		return Row{}, err
	}
	text, err := probe.ExecOut(root, []string{"GOMAXPROCS=1"}, bin, paths...)
	if err != nil {
		return Row{}, err
	}
	var res struct {
		Rules map[string]struct {
			Entered  int `json:"entered"`
			MemoHits int `json:"memo_hits"`
		} `json:"rules"`
		Built    int64 `json:"built"`
		Reached  int64 `json:"reached"`
		Inputs   int   `json:"inputs"`
		Rejected int   `json:"rejected"`
	}
	if err := json.Unmarshal([]byte(text), &res); err != nil {
		return Row{}, fmt.Errorf("typedcensus: %v", err)
	}
	r := Row{Workload: w.name, Inputs: res.Inputs, Rejected: res.Rejected, Calls: map[string]int{}, Built: res.Built, Reached: res.Reached}
	if r.Inputs == r.Rejected {
		return Row{}, errors.New("ParseValue rejects every input")
	}
	for _, name := range slices.Sorted(maps.Keys(res.Rules)) {
		c := res.Rules[name]
		class, ok := classes[name]
		if !ok {
			return Row{}, fmt.Errorf("the profile names a rule %q that the typed table does not declare", name)
		}
		r.Calls[class] += c.Entered
		r.Total += c.Entered
		if class == classDoor {
			r.MemoHits += c.MemoHits
		}
		if perRule {
			r.Rules = append(r.Rules, RuleRow{Rule: name, Class: class, Entered: c.Entered, MemoHits: c.MemoHits})
		}
	}
	return r, nil
}

// inputPaths returns the files of the inputs of w, writing the benchmark input of a bench workload
// under dir.
func inputPaths(root, dir string, w workload) ([]string, error) {
	if w.input != nil {
		p := filepath.Join(dir, w.name+".in")
		return []string{p}, os.WriteFile(p, []byte(w.input()), 0o644)
	}
	paths, err := filepath.Glob(filepath.Join(root, filepath.Dir(filepath.FromSlash(w.grammar)), "*.txt"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no sample inputs beside %s", w.grammar)
	}
	return paths, nil
}

// generate returns the Go files of the parser of w for internal/bench/typedcensus.
func generate(root string, w workload) ([]result.File, error) {
	path := filepath.Join(root, filepath.FromSlash(w.grammar))
	g, err := grammar.Load(grammar.FromFS(os.DirFS(filepath.Dir(path)), filepath.Base(path)))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	o := common.GenOptions{Module: censusModule, Lib: common.LibImport, Types: true, Observability: true, OmitPackageDoc: true}
	files, err := gensrc.Targets(g, driver.Target{Backend: result.Go, Gen: o})
	if err != nil {
		return nil, err
	}
	return files[0], nil
}

// The patterns of the generated parser that the census reads: the start of ParseValue, with the result
// storage it makes; a call through the memo door of a row of the typed table; a row's framed body or
// Operators Rule; the declaration of the rows' names; and the package clause.
var (
	parseValueStart = regexp.MustCompile(`(?m)^func ParseValue\(input string, opts \.\.\.sxirruntime\.ParseOption\) \([^)]*\) \{\n\ta := &tslabs\{\}\n`)
	memoDoor        = regexp.MustCompile(`p\.CallMemo\(trules\[(\d+)\],`)
	framedBody      = regexp.MustCompile(`(?m)^\ttrules\[(\d+)\]\.Body = `)
	operatorsRule   = regexp.MustCompile(`(?m)^\ttrules\[(\d+)\]\.OperatorsRule = `)
	rulesSpec       = regexp.MustCompile(`(?s)\nvar rulesSpec = \[\.\.\.\]ruleSpec\{\n(.*?)\n\}\n`)
	specName        = regexp.MustCompile(`^\t\{"([^"]+)",`)
	packageClause   = regexp.MustCompile(`(?m)^package (\w+)$`)
)

// prepare returns the class of each rule name of the typed table of the generated files, and the
// files with the hook that makes the result storage of the last ParseValue readable: a line added at
// the start of ParseValue and a file of the package that counts the values taken from its chunks.
func prepare(files []result.File) (map[string]string, []result.File, error) {
	var all strings.Builder
	patched, pkg := false, ""
	out := slices.Clone(files)
	for i, f := range out {
		text := string(f.Content)
		all.WriteString(text)
		if loc := parseValueStart.FindStringIndex(text); loc != nil {
			if patched {
				return nil, nil, errors.New("two files declare ParseValue")
			}
			text = text[:loc[1]] + "\tsxirCensusExt = a\n" + text[loc[1]:]
			out[i].Content = []byte(text)
			patched = true
			m := packageClause.FindStringSubmatch(text)
			if m == nil {
				return nil, nil, fmt.Errorf("%s has no package clause", f.Path)
			}
			pkg = m[1]
		}
	}
	if !patched {
		return nil, nil, errors.New("no ParseValue that makes its result storage as the census expects (a := &tslabs{})")
	}
	text := all.String()
	spec := rulesSpec.FindStringSubmatch(text)
	if spec == nil {
		return nil, nil, errors.New("no declaration of the rows of the typed table (rulesSpec)")
	}
	var names []string
	for _, l := range strings.Split(spec[1], "\n") {
		m := specName.FindStringSubmatch(l)
		if m == nil {
			return nil, nil, fmt.Errorf("rulesSpec: unexpected line %q", l)
		}
		names = append(names, m[1])
	}
	byID := make([]string, len(names))
	for i := range byID {
		byID[i] = classFlat
	}
	mark := func(re *regexp.Regexp, class string) error {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			id, err := strconv.Atoi(m[1])
			if err != nil || id >= len(byID) {
				return fmt.Errorf("a row %s of the typed table that rulesSpec does not declare", m[1])
			}
			if slices.Index(classOrder, class) > slices.Index(classOrder, byID[id]) {
				byID[id] = class
			}
		}
		return nil
	}
	for _, c := range []struct {
		re    *regexp.Regexp
		class string
	}{{memoDoor, classDoor}, {framedBody, classFramed}, {operatorsRule, classOperators}} {
		if err := mark(c.re, c.class); err != nil {
			return nil, nil, err
		}
	}
	classes := map[string]string{}
	for id, name := range names {
		if c, ok := classes[name]; !ok || slices.Index(classOrder, byID[id]) > slices.Index(classOrder, c) {
			classes[name] = byID[id]
		}
	}
	out = append(out, result.File{Path: "sxir_census_hook.go", Content: []byte(fmt.Sprintf(hookSource, pkg))})
	return classes, out, nil
}

// hookSource is the file added to the generated package: it keeps the result storage of the last
// ParseValue and counts the values taken from its chunks of struct types (typed structs and nodes;
// the chunks of list elements are not values).
const hookSource = `package %s

import "reflect"

var sxirCensusExt *tslabs

// SXIRCensusBuilt returns the values of struct types that the last ParseValue took from its result
// storage: for each chunk, the values allocated less those still free.
func SXIRCensusBuilt() int {
	if sxirCensusExt == nil {
		return 0
	}
	s := reflect.ValueOf(sxirCensusExt).Elem()
	n := 0
	for i := 0; i < s.NumField(); i++ {
		f := s.Field(i)
		if f.Kind() != reflect.Struct {
			continue
		}
		free, allocated := f.FieldByName("free"), f.FieldByName("allocated")
		if !free.IsValid() || !allocated.IsValid() || free.Kind() != reflect.Slice || free.Type().Elem().Kind() != reflect.Struct {
			continue
		}
		n += int(allocated.Int()) - free.Len()
	}
	return n
}
`

// hooksSource is the hooks.go of internal/bench/typedcensus for the generated package.
const hooksSource = `//go:build sxir_typedcensus

package main

import (
	gen "` + censusModule + `"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

func parseValue(in string, opts ...sxirruntime.ParseOption) (any, error) { return gen.ParseValue(in, opts...) }

func built() int { return gen.SXIRCensusBuilt() }

const hooked = true
`

// build builds internal/bench/typedcensus with the files of the generated package under dir and
// returns the path of the program.
func build(root, dir string, files []result.File) (string, error) {
	pkg := filepath.Join(root, "internal", "bench", "typedcensus")
	replace := map[string]string{}
	for _, f := range files {
		p := filepath.Join(dir, "gen", filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(p, f.Content, 0o644); err != nil {
			return "", err
		}
		replace[filepath.Join(pkg, "gen", filepath.FromSlash(f.Path))] = p
	}
	hooks := filepath.Join(dir, "hooks.go")
	if err := os.WriteFile(hooks, []byte(hooksSource), 0o644); err != nil {
		return "", err
	}
	replace[filepath.Join(pkg, "hooks.go")] = hooks
	overlay, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		return "", err
	}
	ov := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(ov, overlay, 0o644); err != nil {
		return "", err
	}
	bin := filepath.Join(dir, "typedcensus")
	if _, err := probe.ExecOut(root, nil, "go", "build", "-p", "1", "-tags", "sxir_typedcensus", "-overlay", ov, "-o", bin,
		"./internal/bench/typedcensus"); err != nil {
		return "", err
	}
	return bin, nil
}

func workloadNames() string {
	var names []string
	for _, w := range workloads {
		names = append(names, w.name)
	}
	return strings.Join(names, ",")
}

func repoRoot() (string, error) {
	out, err := probe.ExecOut(".", nil, "go", "env", "GOMOD")
	if err != nil {
		return "", err
	}
	mod := strings.TrimSpace(out)
	if mod == "" || mod == os.DevNull {
		return "", errors.New("run go run ./bench/typed-census inside the repository")
	}
	return filepath.Dir(mod), nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "typed-census:", err)
		os.Exit(1)
	}
}
