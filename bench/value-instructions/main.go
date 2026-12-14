// Command value-instructions measures the instructions that a generated typed parse spends per value
// it builds (docs/performance.md, "Instructions per Value"; design record 102):
//
//	go run ./bench/value-instructions [-workloads LIST] [-n N] [-optimize P] [-opt LIST] [-no-opt LIST] [-compare FLAG] [-o FILE]
//
// For each workload it generates the Go parser of the grammar with -types -recognize -lib import, once
// with the limit controls and once without (-no-limits), builds the program internal/bench/settingsprobe
// for it, and counts the instructions that the process retires while it calls ParseValue, and while
// it calls Recognize, on the workload's input 0 and N times after a first call, with the collector off
// and one P. The difference is the work of N calls alone. Each count is taken twice; the two must agree
// within 0.5%, and a row where they do not is marked and fails the command. The values are those that
// ParseValue builds (package internal/bench/valuecount): the objects of struct, node, error and
// missing types that the result reaches. Each row gives, per call,
//
//	typed    instructions of ParseValue
//	rec      instructions of Recognize
//	values   values built
//	per-value  (typed − rec) / values
//
// and the instructions per byte of input of both, in code points and in bytes (WithUnit(Bytes)).
// With -compare FLAG every row is measured twice, with FLAG off and on (at 1), against the setting
// that -optimize, -opt and -no-opt give.
//
// The counter is /usr/bin/time -l on macOS and perf stat -e instructions:u on Linux. Counts of
// instructions are reproducible on one machine, Go release and target, but they are not times: run
// the command as a shared heavy job, not in a measurement window.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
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

// A workload is a grammar with the input of its benchmark workload (package bench).
type workload struct {
	name, grammar string
	input         func() string
}

var workloads = []workload{
	{"json", "testdata/grammars/json/json.sxir", func() string { return inputs.JSONInput(256 << 10) }},
	{"csv", "testdata/grammars/csv/csv.sxir", func() string { return inputs.CSVInput(5000) }},
	{"xml", "testdata/grammars/xml/xml.sxir", func() string { return inputs.XMLInput(256 << 10) }},
	{"calc", "examples/calculator/calc.sxir", func() string { return inputs.ArithInput(20000) }},
	{"calclr", "examples/calculator/calc_lr.sxir", func() string { return inputs.ArithInput(20000) }},
	{"minilang", "examples/minilang/minilang.sxir", func() string { return inputs.MinilangInput(300, 0) }},
}

// The APIs that a row measures: the typed parse and the recognizer, in code points and in bytes.
var probeAPIs = []string{"parse-value", "recognize", "parse-value-bytes", "recognize-bytes"}

// spreadLimit is the largest relative difference of the two counts of one call that a row accepts.
const spreadLimit = 0.005

// A setting is what the generation sets against its profile.
type setting struct {
	profile string
	opt     map[string]int
	noOpt   []string
}

func (s setting) String() string {
	var parts []string
	if s.profile != "" {
		parts = append(parts, "optimize="+s.profile)
	}
	for _, n := range slices.Sorted(maps.Keys(s.opt)) {
		parts = append(parts, fmt.Sprintf("opt %s=%d", n, s.opt[n]))
	}
	for _, n := range s.noOpt {
		parts = append(parts, "no-opt "+n)
	}
	if len(parts) == 0 {
		return "default"
	}
	return strings.Join(parts, ", ")
}

// A Row is the measurement of one parser on one input in one position unit.
type Row struct {
	Workload string `json:"workload"`
	Setting  string `json:"setting"`
	Limits   bool   `json:"limits"`
	Unit     string `json:"unit"`
	Bytes    int    `json:"bytes"`
	Values   int64  `json:"values"`
	// Typed and Rec are the instructions of one call of ParseValue and of Recognize.
	Typed float64 `json:"typed"`
	Rec   float64 `json:"rec"`
	// Spread is the larger relative difference of the two counts of either call.
	Spread float64 `json:"spread"`
}

// PerValue is (Typed − Rec) / Values.
func (r Row) PerValue() float64 {
	if r.Values == 0 {
		return math.NaN()
	}
	return (r.Typed - r.Rec) / float64(r.Values)
}

func run() error {
	names := flag.String("workloads", "json,csv,xml,calc,calclr,minilang", "the workloads, comma-separated: "+workloadNames())
	n := flag.Int("n", 20, "the calls that a count measures beyond the first")
	profile := flag.String("optimize", "", "the optimization profile, as sxir gen -optimize takes it")
	opt := flag.String("opt", "", "optimizations to give a value, as sxir gen -opt takes them")
	noOpt := flag.String("no-opt", "", "optimizations to turn off, as sxir gen -no-opt takes them")
	compare := flag.String("compare", "", "a flag to measure off and on (at 1) in every row")
	out := flag.String("o", "", "a file for the rows as JSON")
	work := flag.String("work", "", "the directory for the parsers and programs (default: a temporary one, removed after)")
	flag.Parse()
	if flag.NArg() != 0 || *n < 1 {
		return fmt.Errorf("usage: value-instructions [flags], with -n of at least 1")
	}
	root, err := repoRoot()
	if err != nil {
		return err
	}
	base := setting{profile: *profile}
	if base.opt, err = driver.ParseValues(*opt); err != nil {
		return fmt.Errorf("-opt: %w", err)
	}
	if *noOpt != "" {
		base.noOpt = strings.Split(*noOpt, ",")
	}
	if err := checkSetting(base); err != nil {
		return err
	}
	settings := []setting{base}
	if *compare != "" {
		if err := driver.CheckOptimizable(*compare); err != nil {
			return fmt.Errorf("-compare: %w", err)
		}
		off, on := base, base
		off.opt, on.opt = maps.Clone(base.opt), maps.Clone(base.opt)
		if off.opt == nil {
			off.opt, on.opt = map[string]int{}, map[string]int{}
		}
		off.opt[*compare], on.opt[*compare] = 0, 1
		if err := checkSetting(on); err != nil {
			return err
		}
		settings = []setting{off, on}
	}
	var chosen []workload
	for _, name := range strings.Split(*names, ",") {
		i := slices.IndexFunc(workloads, func(w workload) bool { return w.name == name })
		if i < 0 {
			return fmt.Errorf("-workloads: no workload %q (%s)", name, workloadNames())
		}
		chosen = append(chosen, workloads[i])
	}
	counter, err := instructionCounter()
	if err != nil {
		return err
	}
	dir := *work
	if dir == "" {
		if dir, err = os.MkdirTemp("", "value-instructions-"); err != nil {
			return err
		}
		defer os.RemoveAll(dir)
	}
	var rows []Row
	unstable := false
	fmt.Printf("%-9s %-9s %-10s %8s %10s %12s %12s %10s %9s %9s %7s  %s\n",
		"workload", "limits", "unit", "bytes", "values", "typed", "rec", "per-value", "typed/B", "rec/B", "spread", "setting")
	for _, w := range chosen {
		in := w.input()
		inPath := filepath.Join(dir, w.name+".in")
		if err := os.WriteFile(inPath, []byte(in), 0o644); err != nil {
			return err
		}
		for si, s := range settings {
			for _, limits := range []bool{true, false} {
				r, err := measure(root, filepath.Join(dir, fmt.Sprintf("%s-%d-%t", w.name, si, limits)), w, s, limits, inPath, len(in), *n, counter)
				if err != nil {
					return fmt.Errorf("%s (%s, limits %t): %w", w.name, s, limits, err)
				}
				for _, row := range r {
					mark := ""
					if row.Spread > spreadLimit {
						mark, unstable = " UNSTABLE", true
					}
					rows = append(rows, row)
					lim := "limits"
					if !row.Limits {
						lim = "no-limits"
					}
					fmt.Printf("%-9s %-9s %-10s %8d %10d %12.0f %12.0f %10.1f %9.1f %9.1f %6.2f%%  %s%s\n",
						row.Workload, lim, row.Unit, row.Bytes, row.Values, row.Typed, row.Rec, row.PerValue(),
						row.Typed/float64(row.Bytes), row.Rec/float64(row.Bytes), 100*row.Spread, row.Setting, mark)
				}
			}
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
	if unstable {
		return fmt.Errorf("the two counts of a call differ by more than %.1f%% in a row marked UNSTABLE: measure on a quieter machine", 100*spreadLimit)
	}
	return nil
}

// checkSetting reports a profile or a flag that the generation does not know, or a value that a
// flag does not take, as sxir gen does.
func checkSetting(s setting) error {
	p, err := driver.Profile(s.profile)
	if err != nil {
		return fmt.Errorf("-optimize: %w", err)
	}
	if err := driver.CheckOptimizable(slices.Sorted(maps.Keys(s.opt))...); err != nil {
		return fmt.Errorf("-opt: %w", err)
	}
	for _, n := range slices.Sorted(maps.Keys(s.opt)) {
		if p, err = p.With(n, s.opt[n]); err != nil {
			return fmt.Errorf("-opt: %w", err)
		}
	}
	if err := driver.CheckOptimizable(s.noOpt...); err != nil {
		return fmt.Errorf("-no-opt: %w", err)
	}
	if _, err := p.Without(s.noOpt...); err != nil {
		return fmt.Errorf("-no-opt: %w", err)
	}
	return nil
}

// measure generates the parser of w in setting s, with or without the limit controls, builds the
// program that calls it under dir, and measures it on the input at inPath, of size bytes, in both
// position units.
func measure(root, dir string, w workload, s setting, limits bool, inPath string, size, n int, counter func(args []string) (uint64, error)) ([]Row, error) {
	files, err := generate(root, w, s, limits)
	if err != nil {
		return nil, err
	}
	bin, err := probe.BuildSettingsProbe(root, dir, nil, files, probeAPIs)
	if err != nil {
		return nil, err
	}
	text, err := probe.ExecOut(root, []string{"GOGC=off", "GOMAXPROCS=1"}, bin, "-what", "values", inPath)
	if err != nil {
		return nil, err
	}
	var v struct {
		Values      int64 `json:"values"`
		ValueErrors int   `json:"value_errors"`
	}
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		return nil, fmt.Errorf("settingsprobe -what values: %v", err)
	}
	if v.ValueErrors != 0 {
		return nil, errors.New("ParseValue rejects the input")
	}
	perCall := func(api string) (float64, float64, error) {
		var diffs [2]float64
		for i := range diffs {
			args := func(k int) []string {
				return []string{bin, "-what", "repeat", "-api", api, "-n", strconv.Itoa(k), inPath}
			}
			i0, err := counter(args(0))
			if err != nil {
				return 0, 0, err
			}
			iN, err := counter(args(n))
			if err != nil {
				return 0, 0, err
			}
			diffs[i] = (float64(iN) - float64(i0)) / float64(n)
		}
		mean := (diffs[0] + diffs[1]) / 2
		return mean, math.Abs(diffs[0]-diffs[1]) / math.Max(math.Abs(mean), 1), nil
	}
	var rows []Row
	for _, unit := range []string{"codepoints", "bytes"} {
		suffix := ""
		if unit == "bytes" {
			suffix = "-bytes"
		}
		typed, st, err := perCall("parse-value" + suffix)
		if err != nil {
			return nil, err
		}
		rec, sr, err := perCall("recognize" + suffix)
		if err != nil {
			return nil, err
		}
		rows = append(rows, Row{Workload: w.name, Setting: s.String(), Limits: limits, Unit: unit, Bytes: size,
			Values: v.Values, Typed: typed, Rec: rec, Spread: max(st, sr)})
	}
	return rows, nil
}

// generate returns the Go files of the parser of w for the program internal/bench/settingsprobe.
func generate(root string, w workload, s setting, limits bool) ([]result.File, error) {
	path := filepath.Join(root, filepath.FromSlash(w.grammar))
	g, err := grammar.Load(grammar.FromFS(os.DirFS(filepath.Dir(path)), filepath.Base(path)))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	o := common.GenOptions{Module: probe.SettingsProbeModule, Lib: common.LibImport, Types: true, Recognize: true,
		NoLimitControls: !limits, OmitPackageDoc: true, Optimize: s.profile, Opt: s.opt, NoOpt: s.noOpt}
	files, err := gensrc.Targets(g, driver.Target{Backend: result.Go, Gen: o})
	if err != nil {
		return nil, err
	}
	return files[0], nil
}

// instructionCounter returns a function that runs a command and returns the instructions that it
// retires in user mode, by the counter of the operating system.
func instructionCounter() (func(args []string) (uint64, error), error) {
	var tool string
	var argv func([]string) []string
	switch runtime.GOOS {
	case "darwin":
		tool = "/usr/bin/time"
		argv = func(args []string) []string { return append([]string{"-l"}, args...) }
	case "linux":
		tool = "perf"
		argv = func(args []string) []string {
			return append([]string{"stat", "-x", ",", "-e", "instructions:u", "--"}, args...)
		}
	default:
		return nil, fmt.Errorf("no counter of instructions on %s: the command uses /usr/bin/time -l on macOS and perf stat on Linux", runtime.GOOS)
	}
	re := countPatterns[runtime.GOOS]
	if _, err := exec.LookPath(tool); err != nil {
		return nil, fmt.Errorf("the counter of instructions: %w", err)
	}
	return func(args []string) (uint64, error) {
		cmd := exec.Command(tool, argv(args)...)
		cmd.Env = append(os.Environ(), "GOGC=off", "GOMAXPROCS=1")
		cmd.Stdout = io.Discard
		var stderr strings.Builder
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return 0, fmt.Errorf("%s: %w\n%s", strings.Join(args, " "), err, stderr.String())
		}
		m := re.FindStringSubmatch(stderr.String())
		if m == nil {
			return 0, fmt.Errorf("%s %s wrote no count of instructions:\n%s", tool, strings.Join(args, " "), stderr.String())
		}
		return strconv.ParseUint(m[1], 10, 64)
	}, nil
}

// countPatterns find the count of instructions in what the counter of each operating system writes
// to standard error: a line of /usr/bin/time -l, and the CSV line of perf stat -x ,.
var countPatterns = map[string]*regexp.Regexp{
	"darwin": regexp.MustCompile(`(?m)^\s*(\d+)\s+instructions retired\s*$`),
	"linux":  regexp.MustCompile(`(?m)^(\d+),[^,]*,instructions(:u)?,`),
}

func workloadNames() string {
	var names []string
	for _, w := range workloads {
		names = append(names, w.name)
	}
	return strings.Join(names, ", ")
}

func repoRoot() (string, error) {
	out, err := probe.ExecOut(".", nil, "go", "env", "GOMOD")
	if err != nil {
		return "", err
	}
	mod := strings.TrimSpace(out)
	if mod == "" || mod == os.DevNull {
		return "", errors.New("run go run ./bench/value-instructions inside the repository")
	}
	return filepath.Dir(mod), nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "value-instructions:", err)
		os.Exit(1)
	}
}
