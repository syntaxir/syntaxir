package libprint

import (
	"fmt"
	"go/types"
	"regexp"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec/compose"
)

// ctxCallee matches a call of a method of an argument in the Go form of an operation.
var ctxCallee = regexp.MustCompile(`\ba(\d+)\.([A-Za-z_]\w*)\(`)

// TestRecordingIsDeclared holds the declared effects of the operations of action expressions to the Go
// libraries: an operation whose form reaches the method that records a value made (ActCtx.made), through
// the static calls of the library, declares that it writes the component made. The lowering derives from
// the declarations which actions must forget what they recorded (action.Records), so an operation that
// recorded without declaring it would leave its values in the list of the parser.
func TestRecordingIsDeclared(t *testing.T) {
	pkg, callees, _, _, _ := libCalls(t)
	method := func(typ, name string) *types.Func {
		obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(pkg.Scope().Lookup(typ).Type()), true, pkg, name)
		f, _ := obj.(*types.Func)
		if f == nil {
			return nil
		}
		return f.Origin()
	}
	roots := map[*types.Func]bool{}
	for _, typ := range []string{"ActCtx", "TActCtx"} {
		made := method(typ, "made")
		if made == nil {
			t.Fatalf("the Go library has no method %s.made", typ)
		}
		roots[made] = true
	}
	// The zero value of a field of a typed struct, which generated code makes and records (MadeOf): the
	// static calls end at the method of the interface.
	zero := 0
	for _, cs := range callees {
		for _, f := range cs {
			if f.Name() == "TZeroField" {
				roots[f] = true
				zero++
			}
		}
	}
	if zero == 0 {
		t.Fatal("no call of TZeroField in the Go library")
	}
	records := reaching(callees, roots)
	base := compose.Build()
	m := &code.Module{Components: slices.Clip(base.Components), Handles: slices.Clip(base.Handles), Ops: slices.Clip(base.Ops)}
	action.DeclareLeaves(m)
	var got []string
	for _, o := range m.Ops {
		for _, typed := range []bool{false, true} {
			ctx := "ActCtx"
			if typed {
				ctx = "TActCtx"
			}
			var fns []*types.Func
			if leaf, ok := strings.CutPrefix(o.Name, "action."); ok && o.Component == action.Runtime {
				// The generated code calls the leaf by its name.
				if f := method(ctx, "Action"+strings.ToUpper(leaf[:1])+leaf[1:]); f != nil {
					fns = append(fns, f)
				}
			} else {
				form, called, ok := opCallees(t, pkg, o, typed)
				if !ok {
					continue
				}
				fns = called
				for _, c := range ctxCallee.FindAllStringSubmatch(form, -1) {
					var i int
					fmt.Sscan(c[1], &i)
					if o.Params[i].Type == code.THandle(action.Act) {
						if f := method(ctx, c[2]); f != nil {
							fns = append(fns, f)
						}
					}
				}
			}
			if slices.ContainsFunc(fns, func(f *types.Func) bool { return records[f] }) {
				got = append(got, o.Name)
				if !slices.Contains(o.Writes, action.Made) {
					t.Errorf("%s (typed %v) records a value made and does not declare that it writes %s", o.Name, typed, action.Made)
				}
			}
		}
	}
	// The operations that the check must see.
	for _, want := range []string{"act.made", "node.zero", action.OpActionFieldOperand} {
		if !slices.Contains(got, want) {
			t.Errorf("the check does not see that %s records; it sees %q", want, slices.Compact(got))
		}
	}
}
