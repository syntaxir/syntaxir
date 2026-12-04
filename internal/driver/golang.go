package driver

import (
	"fmt"

	"syntaxir.dev/sxir/internal/backend/codegen"
	"syntaxir.dev/sxir/internal/backend/codegen/common"
	gobackend "syntaxir.dev/sxir/internal/backend/codegen/golang"
	gopass "syntaxir.dev/sxir/internal/backend/codegen/golang/pass"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/internal/pass/pipe"
)

// The pipeline of a Go target:
//
//	with target=go {
//	  each go-tables {
//	    core-config { ... }
//	  }
//	  each action-tables { ... }
//	  dispatch
//	  plan!
//	  each planned-tables {
//	    with table-config { flowlower! ... }
//	  }
//	  print-go!
//	}
//
// go-tables splits the program into the tables that the Go parser of the target has (gobackend.Decide): the
// Node table, the recognizer, the typed table and their traced copies, each labeled as its dumps
// are. Its join gives the Core modules of the tables with what the program and its tables are planned
// from (cores). action-tables lowers the actions of each table into its Action module (actions),
// the pass dispatch chooses the guards that the tables keep (flowplan.Dispatching), and
// plan! plans them. planned-tables splits the plan into the planned tables and joins
// them, at the Exec stage, into tables@exec, numbering the expectation table of the Node and
// recognizer tables. print-go prints the parser of the target from them.

// goTables is the split go-tables. It splits the program for the Go target of the scope it runs
// in (codegen.TargetFeature), whose parser it decides: the typed entry points of a rule build its
// values directly where gobackend.TypedDirectRules is on and its decision at the rule applies, and the
// typed tables hold a text slot as a range where gobackend.TextCaptures is on and its decision at the
// slot applies.
var goTables = pipe.RegisterSplit(programIR, tableIR, corepass.IR, plandata.CoresIR, &pipe.Split[*Program, common.TableSource, *core.Module, *plandata.Cores]{
	Name: "go-tables", Labels: gobackend.TableLabels, Features: []pipe.FeatureID{codegen.TargetFeature.ID()},
	Params: []string{gobackend.TypedDirectRules, gobackend.TextCaptures}, Patterns: []string{gobackend.TypedDirectRules, gobackend.TextCaptures},
	Parts: func(x pipe.SplitCtx, _ *Program) ([]common.TableSource, []string, error) {
		t, err := goTarget(x)
		if err != nil {
			return nil, nil, err
		}
		d, err := t.Decide(func(r *common.Rule) bool {
			return x.Value(gobackend.TypedDirectRules) != 0 && x.Allow(gobackend.TypedDirectRules, gobackend.TypedEntry(r.Name))
		})
		if err != nil {
			return nil, nil, err
		}
		return d.Sources(), d.Labels(), nil
	},
	Join: func(x pipe.SplitCtx, _ *Program, mods []*core.Module) (*plandata.Cores, error) {
		t, err := goTarget(x)
		if err != nil {
			return nil, err
		}
		d, err := t.Decision()
		if err != nil {
			return nil, err
		}
		// The typed tables of the program and of its insertion program have the same text slots, so each
		// slot is asked about once.
		on := x.Value(gobackend.TextCaptures) != 0
		texts := map[gobackend.TextSlotSite]bool{}
		return d.Cores(mods, func(s gobackend.TextSlotSite) bool {
			a, ok := texts[s]
			if !ok {
				a = on && x.Allow(gobackend.TextCaptures, s)
				texts[s] = a
			}
			return a
		}), nil
	},
})

// goTarget returns the Go target of the scope of x.
func goTarget(x pipe.SplitCtx) (*gobackend.Target, error) {
	target := pipe.SplitFeature(x, codegen.TargetFeature)
	t, ok := target.(*gobackend.Target)
	if !ok {
		return nil, fmt.Errorf("internal error: the split go-tables runs for the target %s", target.Backend())
	}
	return t, nil
}

// goPipeline returns the pipeline of a Go target.
func goPipeline() assembled {
	p := pipe.Then3(
		pipe.Then3(pipe.Each(goTables, coreConfig()), pipe.Then(actions(goActions), pipe.Of(flowplan.Dispatching)), pipe.Of(flowplan.Planning)),
		pipe.Each(plannedTables, lowering(gobackend.FlowTarget, gopass.Pipeline)),
		pipe.Of(gobackend.Printing))
	return assembled{pipeline: p, steps: []string{Elaborate, "each go-tables", gobackend.Printing.Name()}}
}
