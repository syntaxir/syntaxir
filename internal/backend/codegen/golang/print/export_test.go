package print

import (
	"bytes"
	"fmt"
	"maps"
	"slices"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/internal/ir/code/exec/stores"
	"syntaxir.dev/sxir/internal/middleend/execlower/execdata"
)

// The tests of package gogen_test compile grammars with the engine, which imports packages that
// the generator must not depend on, so they cannot live in package print. These declarations
// expose to them the unexported internals that they check.

type (
	Dvar         = dvar
	LiveRules    = liveRules
	RuleKey      = ruleKey
	ShakeUnit    = shakeUnit
	TypesPackage = typesPackage
)

const LibImportPath = libImportPath

// RepresentableRules returns for each rule of values, a rule and the resolved type of its value, whether the typed
// library can build its value, and the number of rules looked into for all of them.
func RepresentableRules(values map[string]types.Ty) (map[string]bool, int) {
	t := &TypedGen{ValueResolver: common.ValueResolver{Vres: values}}
	built := map[string]bool{}
	for r := range values {
		built[r] = t.representable(common.Vrule{Name: r})
	}
	return built, t.ruleLooks
}

// ClassReject is the condition that a character is not in a class.
var ClassReject = classReject

// ExecVarsError returns the error that the check of the variables of a printed body gives, for a body
// whose text is text and whose locals dead are not declared.
func ExecVarsError(text string, dead ...string) error {
	g := &Generator{}
	res := &BodyResult{Text: text, Stores: &stores.Result{Dead: map[string]bool{}}}
	for _, v := range dead {
		res.Stores.Dead[v] = true
	}
	(&primPrinter{g: g}).execVars(&execdata.Lowered{}, res)
	return g.PrintErr
}

var (
	ClassBits          = classBits
	DeclaredNames      = declaredNames
	DefaultPackageName = defaultPackageName
	FreeIdents         = freeIdents
	KeptUnits          = keptUnits
	LoadLib            = loadLib
	QualifyLib         = qualifyLib
	RuleTableLimits    = ruleTableLimits
	ShakableVar        = shakableVar
	ShakeVars          = shakeVars
	TrimComments       = trimComments
	VarLinesExcept     = varLinesExcept
)

// ReachFrom calls reachFrom.
func (l *LiveRules) ReachFrom(roots []RuleKey) { l.reachFrom(roots) }

// MissingBodies calls missingBodies.
func (l *LiveRules) MissingBodies(table string, printed map[RuleKey]bool) []RuleKey {
	return l.missingBodies(table, printed)
}

// LoweredActionNames returns the names of the library functions and methods that only lowered action expressions call.
func LoweredActionNames() []string { return loweredActionNames() }

// CheckDiscarded is Generator.checkDiscarded of a generator that discarded the functions named, on
// the files of the given paths and contents.
func CheckDiscarded(discarded []string, files map[string]string) error {
	var fs []common.GeneratedFile
	for _, path := range slices.Sorted(maps.Keys(files)) {
		fs = append(fs, common.GeneratedFile{Path: path, Content: []byte(files[path])})
	}
	return (&Generator{discarded: discarded}).checkDiscarded(fs)
}

// CheckShake returns an error unless the pruning of the Go library of opts for the features fs and the
// parser's own files writes the same bytes as the reference that formats what it writes, and gofmt
// leaves what it writes unchanged (checkShake). With lib, the copy of the library that the generation
// wrote for the parser, it also requires the pruning to be that copy.
func CheckShake(opts common.GenOptions, fs common.FeatureSet, parser, lib []common.GeneratedFile) error {
	info, err := loadLib(opts)
	if err != nil {
		return err
	}
	roots, api, err := libRoots(parser)
	if err != nil {
		return err
	}
	if err := checkShake(info.files, fs, roots, api); err != nil {
		return err
	}
	if lib == nil {
		return nil
	}
	pruned, err := pruneLib(info.files, fs, roots, api)
	if err != nil {
		return err
	}
	copied, err := copyLib(opts, pruned)
	if err != nil {
		return err
	}
	if len(copied) != len(lib) {
		var a, b []string
		for _, f := range copied {
			a = append(a, f.Path)
		}
		for _, f := range lib {
			b = append(b, f.Path)
		}
		return fmt.Errorf("the pruning has the files %v, the generation wrote %v", a, b)
	}
	for i := range copied {
		if copied[i].Path != lib[i].Path || !bytes.Equal(copied[i].Content, lib[i].Content) {
			return fmt.Errorf("the pruning's %s is not the %s that the generation wrote", copied[i].Path, lib[i].Path)
		}
	}
	return nil
}

// EmbeddedLibDir is the directory of the copy of the library in the files of a generated parser.
const EmbeddedLibDir = embeddedLibDir

// LibUnitNames returns the names of the top-level declarations of the Go library of opts, in order.
func LibUnitNames(opts common.GenOptions) ([]string, error) {
	info, err := loadLib(opts)
	if err != nil {
		return nil, err
	}
	a, err := parseLibUnits(info.files)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, u := range a.units {
		out = append(out, u.names...)
	}
	return out, nil
}

// SetCellsVProbe sets the probe on the printer's choice of string cells without a range (nil removes it).
func SetCellsVProbe(f func(r *common.Rule, v, keeps bool) bool) { cellsVProbe = f }

// TypeHelperNames returns the names of the helpers that the printer can declare for the types of a grammar named
// names, each type taken as a struct, a string node and a join, with the masks 1 and 0x1e of its fields.
func TypeHelperNames(names []string) []string {
	var out []string
	for _, n := range names {
		out = append(out, "tmk_"+n)
		for _, mask := range []uint64{1, 0x1e} {
			out = append(out, elemCtorName(n, mask))
		}
		for _, ctx := range []bool{false, true} {
			for _, static := range []uint64{0, 1, 0x1e} {
				for _, elems := range []uint64{0, 1, 0x1e} {
					out = append(out, staticCtor{typ: n, static: static, elems: elems, ctx: ctx}.name())
				}
			}
		}
		for _, kind := range []string{"tstr", "tlit", "tread", "tcell", "toff", "tbox"} {
			out = append(out, strHelper(kind, n))
		}
		for _, kind := range []string{"", "Node", "Box", "Hit", "Memo"} {
			out = append(out, joinHelper(kind, "tjoin_"+n))
		}
		for _, from := range names {
			if from != n {
				out = append(out, joinUpName("tjoin_"+n, "tjoin_"+from))
			}
		}
	}
	return out
}

// SetFastLowering sets whether the fast tier's printer makes the lowering name (fastLowerings) or asks the
// condition name (inlineConditions), for checkFastTierMutants and TestFastInlinedCalls, and returns a function that
// restores the default.
func SetFastLowering(name string, on bool) func() {
	for _, m := range []map[string]bool{fastLowerings, inlineConditions} {
		if _, ok := m[name]; ok {
			m[name] = on
			return func() { m[name] = true }
		}
	}
	panic("no lowering " + name)
}

// SetFastNodeLowering is SetFastLowering for a lowering of the fast tier of Parse (fastNodeLowerings), or for one that
// it shares with Recognize.
func SetFastNodeLowering(name string, on bool) func() {
	if _, ok := fastNodeLowerings[name]; !ok {
		return SetFastLowering(name, on)
	}
	fastNodeLowerings[name] = on
	return func() { fastNodeLowerings[name] = true }
}

// FastNodeLowerings returns the names of the lowerings of the fast tier of Parse, with those that it shares with
// Recognize.
func FastNodeLowerings() []string {
	return slices.Concat(slices.Sorted(maps.Keys(fastNodeLowerings)), []string{"units", "poll", "nesting", "door", "storeEnd", "fold"})
}

// SetTypedFastLowering is SetFastLowering for a lowering of the typed fast tier's printer, which it shares with
// that of the recognizer or makes alone (fastTypedLowerings).
func SetTypedFastLowering(name string, on bool) func() {
	if _, ok := fastTypedLowerings[name]; !ok {
		return SetFastLowering(name, on)
	}
	fastTypedLowerings[name] = on
	return func() { fastTypedLowerings[name] = true }
}

// TypedFastLowerings returns the names of the lowerings that only the typed fast tier's printer makes.
func TypedFastLowerings() []string { return slices.Sorted(maps.Keys(fastTypedLowerings)) }

// FastLowerings returns the names of the fast tier's lowerings (fastLowerings).
func FastLowerings() []string { return slices.Sorted(maps.Keys(fastLowerings)) }
