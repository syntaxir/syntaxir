package engine

import (
	"fmt"

	"syntaxir.dev/sxir/internal/runtime/state"
)

// admitParse validates fixed metadata and resolves the limits (state.ResolveLimits) for the input src
// (source) before caller Context methods; stream requires a start rule with a #stream repetition. Callers
// resolve an empty start to the default start rule first. Lazy setup
// is not charged, but active calls check immediately around each component. It resolves the rule
// in the closure family f that the parse runs, building that family on first use.
func (prog *Program) admitParse(start string, o ParseOptions, f state.Family, stream bool, src source) (*Program, *state.Rule, *state.BudgetControl, error) {
	if err := prog.CheckStart(start); err != nil {
		return nil, nil, nil, err
	}
	if err := admitMissing(o); err != nil {
		return nil, nil, nil, err
	}
	if o.MissingTokens > 0 && prog.HasMissing && !prog.insertion {
		ins, err := prog.insertionProgram()
		if err != nil {
			return nil, nil, nil, err
		}
		return ins.admitParse(start, o, f, stream, src)
	}
	if _, err := state.DepthLimit(o, prog.backend(o.Backend)); err != nil {
		return nil, nil, nil, err
	}
	lim, adaptive, lazy, err := src.limits(o)
	if err != nil {
		return nil, nil, nil, err
	}
	if o.Context == nil && lim.Compute == 0 && lim.Memory == 0 && o.ComputeReport == nil {
		if o.Recognize {
			if _, err := prog.preflightRule(o.Backend, start, stream); err != nil {
				return nil, nil, nil, err
			}
			active, err := prog.Recognizer()
			if err != nil {
				return nil, nil, nil, err
			}
			r, err := active.rule(o.Backend, start, f, nil)
			return active, r, nil, err
		}
		r, err := prog.rule(o.Backend, start, f, nil)
		if err != nil {
			return nil, nil, nil, err
		}
		if stream && !r.Stream {
			return nil, nil, nil, fmt.Errorf("rule %s has no #stream repetition", start)
		}
		return prog, r, nil, nil
	}
	isStream, err := prog.preflightRule(o.Backend, start, stream)
	if err != nil {
		return nil, nil, nil, err
	}
	if stream && !isStream {
		return nil, nil, nil, fmt.Errorf("rule %s has no #stream repetition", start)
	}
	if o.Recognize {
		if err := prog.recognizable(); err != nil {
			return nil, nil, nil, err
		}
	}
	c := state.NewBudgetControl(o.Context, lim)
	if c == nil && o.ComputeReport != nil {
		c = state.NewReportControl(lim) // it counts, and limits nothing
	}
	if !state.BudgetControlsEnabled && c != nil {
		return nil, nil, nil, state.ErrNoControls
	}
	if c != nil {
		c.Adaptive, c.Lazy = adaptive, lazy
		if o.Limits.Compute == 0 && lim.Compute != 0 {
			c.PassDefault = true // each pass has a default of its own (AddPass)
		}
	}
	c.Check()
	active := prog
	if o.Recognize {
		active, err = prog.Recognizer()
		c.Check()
		if err != nil {
			return nil, nil, nil, err
		}
	}
	active, err = active.prepareControlledProgram(o.Backend, c)
	if err != nil {
		return nil, nil, nil, err
	}
	r, err := active.prepareControlledRule(o.Backend, start, f, c)
	return active, r, c, err
}

// preflightRule uses compilation metadata without materializing a Module or VM.
// Programs loaded from a compiled grammar already own their validated immutable module.
func (prog *Program) preflightRule(b Backend, name string, stream bool) (bool, error) {
	switch prog.backend(b) {
	case Closure:
		if prog.src == nil {
			return false, errClosureNeedsSource
		}
	case Bytecode, BytecodeIterative:
	default:
		return false, fmt.Errorf("unknown backend %d", b)
	}
	if prog.src != nil {
		r := prog.ByName[name]
		if r == nil {
			return false, fmt.Errorf("rule %s is not defined", name)
		}
		return r.Stream, nil
	}
	if prog.Bytecode != nil {
		for i, ri := range prog.Bytecode.Rules {
			if prog.Bytecode.Strings[ri.Name] == name {
				return stream && prog.Bytecode.RuleStreams(i), nil
			}
		}
	}
	return false, fmt.Errorf("rule %s is not defined", name)
}

func (prog *Program) prepareControlledRule(b Backend, name string, f state.Family, c *state.BudgetControl) (*state.Rule, error) {
	if !state.BudgetControlsEnabled || c == nil {
		return prog.rule(b, name, f, nil)
	}
	if prog.backend(b) == Closure {
		// The family is built on first use: the parse's context interrupts the build of its Core
		// IR, not the closures; the checks before (prepareControlledProgram's last) and after the
		// build observe the parse's context and budget.
		r, err := prog.rule(b, name, f, c)
		c.Check()
		return r, err
	}
	c.Check()
	if _, _, err := prog.moduleActions(f); err != nil {
		return nil, err
	}
	c.Check() // Also the checkpoint immediately before VM preparation.
	if _, err := prog.prepareVM(prog.backend(b), f); err != nil {
		return nil, err
	}
	c.Check()
	return prog.rule(b, name, f, c)
}

// prepareControlledProgram returns the program that runs the closure parses under the budget
// control c: the metered program (meteredProgram), made on first use. Context methods stay outside
// Once so reentrant calls cannot deadlock setup.
func (prog *Program) prepareControlledProgram(b Backend, c *state.BudgetControl) (*Program, error) {
	if !state.BudgetControlsEnabled || c == nil || prog.backend(b) != Closure {
		return prog, nil
	}
	c.Check()
	prog.budgetOnce.Do(func() { prog.budgetProgram = prog.meteredProgram() })
	c.Check()
	if prog.budgetProgram == nil {
		return nil, fmt.Errorf("controlled closure initialization did not complete")
	}
	return prog.budgetProgram, nil
}

// meteredProgram returns the program that runs prog's static program with the metered closure
// graph, whose loops charge the budget for each iteration: its closure families are built from the
// Core IR of prog's, which it shares. It inserts where prog does.
func (prog *Program) meteredProgram() *Program {
	metered := &Program{src: prog.src, core: prog.core, insertion: prog.insertion}
	state.InitSharedProgram(&metered.sharedProgram, prog.Runtime())
	if prog.core != nil {
		prog.core.share()
	}
	return metered
}
