// Package lint is the one validator for status-input.json. Validate returns
// errors (what `pellicle status render` refuses to render) and warnings (what
// render accepts but the author should fix: a field over the word budget, a
// value citation that does not match the values file). It backs
// `pellicle status lint`, `pellicle status render` and the content-gate and
// stop hooks, and counts words with the same strings.Fields logic as render
// (see internal/statusdata).
package lint

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/justinstimatze/pellicle/internal/statusdata"
	"github.com/justinstimatze/pellicle/internal/values"
)

// Kinds of problem.
const (
	KindError    = "error"
	KindBudget   = "budget"
	KindCitation = "citation"
)

// Issue is one problem in status-input.json.
type Issue struct {
	Label string // the field, such as contributions[0].constraining
	Line  string // a sentence naming the field and what is wrong
	Kind  string
}

// Load reads and parses the status-input.json at path.
func Load(path string) (statusdata.StatusData, error) {
	var d statusdata.StatusData
	raw, err := os.ReadFile(path)
	if err != nil {
		return d, fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return d, fmt.Errorf("parse %s: %w", path, err)
	}
	return d, nil
}

// tail returns the last n elements of s and the index of the first.
func tail[T any](s []T, n int) ([]T, int) {
	if len(s) <= n {
		return s, 0
	}
	return s[len(s)-n:], len(s) - n
}

const starter = "REPLACE ME"

// Validate checks d. Errors cover only the entries render shows (the newest
// of each section), numbered as they sit in the file: starter text left from
// -init, a contribution with no pushing or constraining factor, or a bad
// durability. Warnings cover every field over its word budget and, when
// valuesPath is not empty, every value citation. Pass "" to skip citations.
func Validate(d statusdata.StatusData, valuesPath string) (errs, warns []Issue) {
	bad := func(label, what string) {
		errs = append(errs, Issue{label, label + what, KindError})
	}
	isStarter := func(label, text string) {
		if strings.Contains(text, starter) {
			bad(label, " still holds the starter text from -init; write real content first")
		}
	}
	ctx, off := tail(d.Context, statusdata.MaxContext)
	for i, s := range ctx {
		isStarter(fmt.Sprintf("context[%d]", i+off), s)
	}
	cons, off := tail(d.Contributions, statusdata.MaxContributions)
	for i, c := range cons {
		l := fmt.Sprintf("contributions[%d]", i+off)
		isStarter(l+".decision", c.Decision)
		if len(c.Pushing) == 0 {
			bad(l+".pushing", " is empty; name at least one factor")
		} else {
			isStarter(l+".pushing[0]", c.Pushing[0])
		}
		if len(c.Constraining) == 0 {
			bad(l+".constraining", " is empty; name at least one factor")
		} else {
			isStarter(l+".constraining[0]", c.Constraining[0])
		}
		if c.Durability != "provisional" && c.Durability != "durable" {
			bad(l+".durability", fmt.Sprintf(" must be \"provisional\" or \"durable\", got %q", c.Durability))
		}
	}
	seq, off := tail(d.Consequences, statusdata.MaxConsequences)
	for i, c := range seq {
		l := fmt.Sprintf("consequences[%d]", i+off)
		isStarter(l+".next", c.Next)
		isStarter(l+".leads_to", c.LeadsTo)
	}

	for _, f := range statusdata.ExtractFields(d) {
		if words, over := statusdata.OverBudget(f); over && f.Text != "" {
			warns = append(warns, Issue{f.Label, fmt.Sprintf("%s: %d words, budget %d: %q", f.Label, words, f.Budget, f.Text), KindBudget})
		}
	}
	if valuesPath != "" {
		w, err := citations(d, valuesPath)
		if err != nil {
			warns = append(warns, Issue{"values", "values file unreadable, citations not checked: " + err.Error(), KindCitation})
		}
		warns = append(warns, w...)
	}
	return errs, warns
}

// Main runs `pellicle status lint` and returns the exit code: 1 when there is
// an error or a warning.
func Main(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status lint", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("path", "status-input.json", "status-input.json to check")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	d, err := Load(*path)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pellicle status lint: %v\n", err)
		return 1
	}
	errs, warns := Validate(d, values.Path())
	for _, e := range errs {
		_, _ = fmt.Fprintln(stdout, "error: "+e.Line)
	}
	for _, w := range warns {
		_, _ = fmt.Fprintln(stdout, "warning: "+w.Line)
	}
	if len(errs) > 0 {
		_, _ = fmt.Fprintf(stderr, "pellicle status lint: %d error(s): pellicle status render refuses this file until they are fixed\n", len(errs))
	}
	if len(warns) > 0 {
		_, _ = fmt.Fprintf(stderr, "pellicle status lint: %d warning(s): over the length budget or a value citation to fix\n", len(warns))
	}
	if len(errs)+len(warns) > 0 {
		return 1
	}
	_, _ = fmt.Fprintln(stdout, "pellicle status lint: clean")
	return 0
}
