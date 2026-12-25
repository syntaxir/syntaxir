package debugtext

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"syntaxir.dev/sxir/pkg/runtime/instrument"
)

// WriteProfile writes the profile prof of a parse that ended with perr: its totals, a table of
// rules, which are those of prof that are shown, in the order to show them, and what to look at.
func WriteProfile(w io.Writer, prof *instrument.ProfileSnapshot, rules []instrument.RuleProfile, perr error) error {
	all := len(prof.Rules)
	result := "ok"
	if perr != nil {
		result = strings.ReplaceAll(perr.Error(), "\n", "; ")
	}
	fmt.Fprintf(w, "result: %s\n", result)
	fmt.Fprintf(w, "examined %d positions in %s (profiling included)\n", prof.Examined, dur(prof.Time))
	fmt.Fprintf(w, "%d calls, %d body evaluations, %d memo hits (%.0f%% of calls)\n", prof.Calls, prof.Evals, prof.MemoHits, pct(prof.MemoHits, prof.Calls))
	fmt.Fprintf(w, "%d reused repetition elements (completed root calls)\n\n", prof.ReusedElements)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(tw, "rule\tcalls\tevals\tmemo\tmatched\tfailed\trepeats\tconsumed\twasted\ttime\tself\tself%\treused\t")
	for _, r := range rules {
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%s\t%s\t%.1f\t%d\t\n", r.Rule, r.Calls, r.Evals, r.MemoHits, r.Matched, r.Failed, r.Repeats, r.Consumed, r.Wasted, dur(r.Time), dur(r.SelfTime), pct(int(r.SelfTime), int(prof.Time)), r.ReusedElements)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if len(rules) < all {
		fmt.Fprintf(w, "(%d more rules; -n 0 shows all)\n", all-len(rules))
	}
	fmt.Fprintln(w, "\nWhat to look at:")
	for _, h := range prof.Hints() {
		fmt.Fprintf(w, "- %s\n", h)
	}
	return nil
}

func dur(d time.Duration) string {
	switch {
	case d >= time.Second:
		return fmt.Sprintf("%.2fs", d.Seconds())
	case d >= time.Millisecond:
		return fmt.Sprintf("%.2fms", float64(d)/float64(time.Millisecond))
	}
	return fmt.Sprintf("%.1fµs", float64(d)/float64(time.Microsecond))
}

func pct(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}
