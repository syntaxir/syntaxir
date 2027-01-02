package tsconformtest

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"syntaxir.dev/sxir/internal/backend/codegen/typescript"
	"syntaxir.dev/sxir/internal/backend/codegen/typescript/print"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/testing/childexec"
)

//go:embed harness.ts
var harness string

// Config is the part of ref.Config that the bindings of the library read.
type Config struct {
	Rules    int       `json:"rules"`
	Limit    uint64    `json:"limit"`
	MaxDepth int64     `json:"maxDepth"`
	Vars     []int64   `json:"vars"`
	RuleVars [][]int64 `json:"ruleVars"`
	// NoExpectations makes a parse that does not record expectations.
	NoExpectations bool `json:"noExpectations"`
	// CtxRules are the left-recursion shapes of the rules.
	CtxRules []CtxRule `json:"ctxRules"`
	// Missing makes a parse in the missing-token mode.
	Missing bool `json:"missing"`
	// Observed makes a parse that is observed.
	Observed bool `json:"observed"`
	// Document makes a Document parse.
	Document bool `json:"document"`
	// RuleSpecs are the properties and the scripted bodies of the rules, with their seen indexes.
	RuleSpecs []RuleSpec `json:"ruleSpecs"`
	// Oprs are the Operators Rules, the rules of the indexes of RuleRef.
	Oprs []OprRule `json:"oprs"`
	// OprInput is the start of the input of a case of the Operators Rule family and OprLast its last
	// character, empty for x (ref.OprInputText); OprInputLen is the number of its characters.
	OprInput    string `json:"oprInput,omitempty"`
	OprLast     string `json:"oprLast,omitempty"`
	OprInputLen int    `json:"oprInputLen,omitempty"`
	// SourceInfo makes a parse that records source information.
	SourceInfo bool `json:"sourceInfo"`
	// FieldNames are the names of the fields that the cases read, by index (ref.OprFieldNames).
	FieldNames []string `json:"fieldNames"`
}

// RuleSpec is ref.RuleSpec as the bindings read it.
type RuleSpec struct {
	Memo       bool   `json:"memo"`
	DocMemo    bool   `json:"docMemo"`
	Leader     bool   `json:"leader"`
	Positional bool   `json:"positional"`
	Rec        bool   `json:"rec"`
	Threshold  bool   `json:"threshold"`
	StoreAll   bool   `json:"storeAll"`
	Lexical    bool   `json:"lexical"`
	Captures   int64  `json:"captures"`
	Seen       int64  `json:"seen"`
	Body       []Eval `json:"body"`
}

// Eval is one evaluation of a scripted body (ref.Eval).
type Eval struct {
	OK       bool    `json:"ok"`
	Len      int64   `json:"len"`
	Charge   uint64  `json:"charge"`
	Reach    bool    `json:"reach"`
	Errs     []int64 `json:"errs"`
	Captures []int64 `json:"captures"`
}

// CtxRule is the cycle of a rule, whether it is a leader, and whether it can insert a missing token.
type CtxRule struct {
	Cycle   int64 `json:"cycle"`
	Leader  bool  `json:"leader"`
	Missing bool  `json:"missing"`
}

// OprOp is an operator of an Operators Rule.
type OprOp struct {
	Kind  string  `json:"kind"`
	Assoc string  `json:"assoc"`
	Level int64   `json:"level"`
	Line  OprLine `json:"line"`
	// Firsts are the expectations that the line records when it fails at its first terminals.
	Firsts []int64 `json:"firsts,omitempty"`
}

// OprLine is a line of an Operators Rule: the number of its capture slots, the script of its expression, the
// shape of its value (ref.OprShape: "pass", "tuple", "shared" or "none"), whether an action makes it and
// whether that action returns the null value.
type OprLine struct {
	Scope      int64     `json:"scope"`
	Expr       []OprExpr `json:"expr"`
	Shape      string    `json:"shape"`
	Action     bool      `json:"action"`
	NullAction bool      `json:"nullAction,omitempty"`
	OpUnused   bool      `json:"opUnused,omitempty"`
	Fresh      bool      `json:"fresh,omitempty"`
}

// OprExpr is one evaluation of the grammar code of an Operators Rule (ref.OprExpr).
type OprExpr struct {
	OK       bool    `json:"ok"`
	Len      int64   `json:"len"`
	Charge   uint64  `json:"charge"`
	Errs     []int64 `json:"errs"`
	Captures []int64 `json:"captures"`
	Cut      bool    `json:"cut"`
}

// OprRule is an Operators Rule: whether its value is unused, whether its operators have a named node type, its
// operators, its operand lines, whether it skips trivia and the script of its trivia.
type OprRule struct {
	Novalue bool    `json:"novalue"`
	OpType  bool    `json:"opType"`
	Prefix  []OprOp `json:"prefix"`
	Led     []OprOp `json:"led"`
	// PrefixTable and LedTable are the rows of the dispatch tables of the lists, two 32-bit words for
	// each, the low one first; a list without a table has none.
	PrefixTable []uint32  `json:"prefixTable,omitempty"`
	LedTable    []uint32  `json:"ledTable,omitempty"`
	Operands    []OprLine `json:"operands"`
	Skip        bool      `json:"skip"`
	Trivia      []OprExpr `json:"trivia"`
}

// scriptEntry returns the evaluation e as the bindings read it. They run neither missing tokens nor Documents,
// so a script that has any is not one the bindings can run.
func scriptEntry(e ref.Eval, cut bool) OprExpr {
	if len(e.Missing) > 0 || e.Touch > 0 {
		panic("tsconformtest: the scripts of the Operators Rules insert no tokens and examine no input")
	}
	return OprExpr{OK: e.OK, Len: e.Len, Charge: e.Charge, Errs: e.Errs, Captures: e.Captures, Cut: cut}
}

// oprShapes are the names of the shapes of the values of lines.
var oprShapes = map[ref.OprShape]string{ref.OprPass: "pass", ref.OprTuple: "tuple", ref.OprShared: "shared", ref.OprNone: "none",
	ref.OprWrap: "wrap", ref.OprUnit: "unit", ref.OprSpan: "span"}

func oprLine(s ref.OprLineSpec) OprLine {
	l := OprLine{Scope: s.Scope, Shape: oprShapes[s.Shape], Action: s.Action, NullAction: s.NullAction, OpUnused: s.OpUnused, Fresh: s.Fresh}
	for _, e := range s.Expr {
		l.Expr = append(l.Expr, scriptEntry(e.Eval, e.Cut))
	}
	return l
}

func oprRules(rs []ref.OprRule) []OprRule {
	var out []OprRule
	for _, r := range rs {
		ops := func(os []ref.OprOp) []OprOp {
			var l []OprOp
			for _, o := range os {
				l = append(l, OprOp{Kind: o.Kind, Assoc: o.Assoc, Level: o.Level, Line: oprLine(o.Line), Firsts: o.Firsts})
			}
			return l
		}
		table := func(t *ref.OprTable) []uint32 {
			if t == nil {
				return nil
			}
			var words []uint32
			for _, row := range t.Rows {
				words = append(words, uint32(row), uint32(row>>32))
			}
			return words
		}
		rule := OprRule{Novalue: r.Novalue, OpType: r.OpType, Prefix: ops(r.Prefix), Led: ops(r.Led), Skip: r.Skip,
			PrefixTable: table(r.PrefixTable), LedTable: table(r.LedTable)}
		for _, s := range r.Operands {
			rule.Operands = append(rule.Operands, oprLine(s))
		}
		for _, e := range r.Trivia {
			if len(e.Captures) > 0 {
				panic("tsconformtest: the trivia of an Operators Rule sets no captures")
			}
			rule.Trivia = append(rule.Trivia, scriptEntry(e, false))
		}
		out = append(out, rule)
	}
	return out
}

// ConfigOf returns the part of cfg that the bindings read.
func ConfigOf(cfg ref.Config) Config {
	last := ""
	if cfg.OprLast != 0 {
		last = string(cfg.OprLast)
	}
	inputLen := 0
	if len(cfg.Oprs) > 0 {
		inputLen = ref.OprInputLen
	}
	return Config{OprInput: cfg.OprInput, OprLast: last, OprInputLen: inputLen, Rules: cfg.Rules, Limit: cfg.Limit, MaxDepth: cfg.MaxDepth, Vars: cfg.Vars, RuleVars: cfg.RuleVars, NoExpectations: cfg.NoExpectations, CtxRules: ctxRules(cfg), Missing: cfg.Missing, RuleSpecs: ruleSpecs(cfg), Observed: cfg.Observed, Document: cfg.Document, Oprs: oprRules(cfg.Oprs),
		SourceInfo: cfg.SourceInfo, FieldNames: ref.OprFieldNames}
}

// Request is a case for the library: the trace to replay, on a parser made for Family with Config.
type Request struct {
	Family     string `json:"family"`
	Config     Config `json:"config"`
	Controlled bool   `json:"controlled"`
	// Options are the options of the family's parser, as harness.ts reads them.
	Options map[string]any `json:"options"`
	Entries []Entry        `json:"entries"`
}

// Response is what the library answered.
type Response struct {
	Answers []Answer `json:"answers"`
	// Error is a failure of the harness in Node, not a difference of the library.
	Error string `json:"error,omitempty"`
}

// Session is a Node process that holds the library and replays traces on it, one request at a time.
type Session struct {
	t      testing.TB
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	stderr *bytes.Buffer
}

// Sources are the files that a session runs: the library, the printed code of the operations that the
// bindings call, and the bindings.
type Sources struct {
	// Lib is the bundle of a generated parser that holds the whole runtime.
	Lib string
	// Printed is the code that the TypeScript printer prints for the operations (print.OperationMethods),
	// which extends the library's source.
	Printed string
	// Harness is the bindings of this package (harness.ts).
	Harness string
}

// DefaultSources returns the sources of a session on the library lib, which has the default settings of the
// library's own code (typescript.LibSettingsFor).
func DefaultSources(lib string) (Sources, error) {
	return SourcesFor(lib, typescript.LibSettingsFor(pass.Settings{}))
}

// SourcesFor returns the sources of a session on the library lib, which has the settings st of the library's
// own code: the operations are printed as for the parsers of that library.
func SourcesFor(lib string, st print.LibSettings) (Sources, error) {
	p, err := Printed(st)
	if err != nil {
		return Sources{}, err
	}
	return Sources{Lib: lib, Printed: p.Source, Harness: harness}, nil
}

// Start starts Node on the library source lib, which has the default settings, the printed code of the
// operations and the bindings of this package. The process ends with the test.
func Start(t testing.TB, node, lib string) *Session {
	t.Helper()
	s, err := DefaultSources(lib)
	if err != nil {
		t.Fatal(err)
	}
	return StartSources(t, node, s)
}

// StartFor is Start on a library with the settings st (SourcesFor).
func StartFor(t testing.TB, node, lib string, st print.LibSettings) *Session {
	t.Helper()
	s, err := SourcesFor(lib, st)
	if err != nil {
		t.Fatal(err)
	}
	return StartSources(t, node, s)
}

// StartSources is Start with the sources src, which a test may change.
func StartSources(t testing.TB, node string, src Sources) *Session {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{"package.json": `{"type": "module"}` + "\n", "parser.ts": src.Lib + "\n" + src.Printed, "harness.ts": src.Harness} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The harness serves the requests of the test until it ends; it holds no slot of childexec while it waits.
	cmd := childexec.Worker(node, "harness.ts")
	cmd.Dir = dir
	ownGroup(cmd.Cmd)
	s := &Session{t: t, cmd: cmd.Cmd, stderr: &bytes.Buffer{}}
	cmd.Stderr = s.stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	s.in, s.out = in, bufio.NewReaderSize(out, 1<<20)
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting %s: %v", node, err)
	}
	// The process ends with the test, whatever it does: a harness that does not end by itself after its input
	// closes is killed with its group, so that a failed or interrupted run leaves no Node behind.
	t.Cleanup(func() {
		s.in.Close()
		done := make(chan struct{})
		timer := time.AfterFunc(10*time.Second, func() { killGroup(s.cmd) })
		go func() { s.cmd.Wait(); close(done) }()
		<-done
		timer.Stop()
	})
	return s
}

// runTimeout is how long the library may take to answer one request. A request of the suites takes
// milliseconds; a request that takes longer is a loop in the code under test.
const runTimeout = 2 * time.Minute

// Run replays the request on the library.
func (s *Session) Run(req Request) (Response, error) {
	data, err := json.Marshal(req)
	if err != nil {
		return Response{}, err
	}
	// The harness waits between requests without a slot of childexec (Worker); a request holds one.
	defer childexec.Acquire()()
	watchdog := time.AfterFunc(runTimeout, func() {
		s.t.Errorf("node did not answer in %v; its process group is killed", runTimeout)
		killGroup(s.cmd)
	})
	defer watchdog.Stop()
	if _, err := s.in.Write(append(data, '\n')); err != nil {
		return Response{}, fmt.Errorf("node: %v\n%s", err, clip(s.stderr.String()))
	}
	line, err := s.out.ReadBytes('\n')
	if err != nil {
		return Response{}, fmt.Errorf("node: %v\n%s", err, clip(s.stderr.String()))
	}
	var resp Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return Response{}, fmt.Errorf("node answered %q: %v", clip(string(line)), err)
	}
	if resp.Error != "" {
		return resp, fmt.Errorf("the harness in node failed: %s", resp.Error)
	}
	return resp, nil
}

func clip(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 2000 {
		return s[:2000] + "..."
	}
	return s
}

func ctxRules(cfg ref.Config) []CtxRule {
	var out []CtxRule
	for i, r := range cfg.CtxRules {
		out = append(out, CtxRule{Cycle: r.Cycle, Leader: r.Leader, Missing: i < len(cfg.MissingRules) && cfg.MissingRules[i]})
	}
	return out
}

func ruleSpecs(cfg ref.Config) []RuleSpec {
	var out []RuleSpec
	for i, r := range cfg.RuleSpecs {
		s := RuleSpec{Memo: r.Memo, DocMemo: r.DocMemo, Leader: r.Leader, Positional: r.Positional, Rec: r.Rec,
			Threshold: r.Threshold, StoreAll: r.StoreAll, Lexical: r.Lexical,
			Captures: r.Captures, Seen: ref.SeenIndex(cfg.RuleSpecs, int64(i))}
		for _, e := range r.Body {
			s.Body = append(s.Body, Eval{OK: e.OK, Len: e.Len, Charge: e.Charge, Reach: e.Reach, Errs: e.Errs, Captures: e.Captures})
		}
		out = append(out, s)
	}
	return out
}
