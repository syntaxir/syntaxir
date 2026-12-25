package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"syntaxir.dev/sxir/internal/driver/debugtext"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

// profileKeys are the columns profile can sort by, with how to compare two rules (descending,
// except for the name).
var profileKeys = map[string]func(a, b *instrument.RuleProfile) int{
	"self":     func(a, b *instrument.RuleProfile) int { return cmp.Compare(b.SelfTime, a.SelfTime) },
	"time":     func(a, b *instrument.RuleProfile) int { return cmp.Compare(b.Time, a.Time) },
	"calls":    func(a, b *instrument.RuleProfile) int { return cmp.Compare(b.Calls, a.Calls) },
	"evals":    func(a, b *instrument.RuleProfile) int { return cmp.Compare(b.Evals, a.Evals) },
	"memo":     func(a, b *instrument.RuleProfile) int { return cmp.Compare(b.MemoHits, a.MemoHits) },
	"failed":   func(a, b *instrument.RuleProfile) int { return cmp.Compare(b.Failed, a.Failed) },
	"repeats":  func(a, b *instrument.RuleProfile) int { return cmp.Compare(b.Repeats, a.Repeats) },
	"consumed": func(a, b *instrument.RuleProfile) int { return cmp.Compare(b.Consumed, a.Consumed) },
	"wasted":   func(a, b *instrument.RuleProfile) int { return cmp.Compare(b.Wasted, a.Wasted) },
	"name":     func(a, b *instrument.RuleProfile) int { return cmp.Compare(a.Rule, b.Rule) },
}

// profileCmd parses the input once with profiling and prints the cost of each rule.
func profileCmd(args []string, stdin io.Reader, stdout io.Writer) error {
	f := newDebugFlags("profile")
	sortKey := f.fs.String("sort", "self", "column to sort by: self, time, calls, evals, memo, failed, repeats, consumed, wasted, or name")
	rows := f.fs.Int("n", 30, "number of rules to show (0 shows all)")
	format := f.fs.String("f", "text", "output format: text or json")
	p, src, opts, err := f.load(args, stdin)
	if err != nil {
		return err
	}
	less, ok := profileKeys[*sortKey]
	if !ok {
		return fmt.Errorf("unknown sort column %q", *sortKey)
	}
	if *format != "text" && *format != "json" {
		return fmt.Errorf("unknown format %q", *format)
	}
	var prof instrument.Profile
	_, perr := p.Parse(src, append(opts, engine.WithProfile(&prof))...)
	snap := prof.Snapshot()
	rules := slices.Clone(snap.Rules)
	slices.SortStableFunc(rules, func(a, b instrument.RuleProfile) int {
		return cmp.Or(less(&a, &b), cmp.Compare(a.Rule, b.Rule))
	})
	if *rows > 0 && len(rules) > *rows {
		rules = rules[:*rows]
	}
	if *format == "json" {
		// The profile with the rules shown, in their order, and the hints
		out := struct {
			Result string `json:"result"`
			instrument.ProfileSnapshot
			Hints []string `json:"hints"`
		}{"ok", snap, snap.Hints()}
		out.Rules = rules
		if perr != nil {
			out.Result = perr.Error()
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	return debugtext.WriteProfile(stdout, &snap, rules, perr)
}
