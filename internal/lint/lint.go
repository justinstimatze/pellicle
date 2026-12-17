// Package lint checks status-input.json's free-text fields against render's
// word budget, so the author hears about a too-long field when writing it
// instead of finding a trailing "…" in the report. It backs
// `pellicle status lint` and the content-gate hook, and counts words with
// the same strings.Fields logic as render (see internal/statusdata).
package lint

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/justinstimatze/pellicle/internal/statusdata"
	"github.com/justinstimatze/pellicle/internal/values"
)

// Over is one over-budget field.
type Over struct {
	Label string
	Line  string // "label: N words, budget B: "text""
}

// Check reads the status-input.json at path and returns its over-budget
// fields in file order.
func Check(path string) ([]Over, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var d statusdata.StatusData
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	var over []Over
	for _, f := range statusdata.ExtractFields(d) {
		if f.Text == "" {
			continue
		}
		if words, isOver := statusdata.OverBudget(f); isOver {
			over = append(over, Over{f.Label, fmt.Sprintf("%s: %d words, budget %d: %q", f.Label, words, f.Budget, f.Text)})
		}
	}
	return over, nil
}

// Main runs `pellicle status lint` and returns the exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status lint", flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("path", "status-input.json", "status-input.json to check")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	over, err := Check(*path)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pellicle status lint: %v\n", err)
		return 1
	}
	cited, err := Values(*path, values.Path())
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "pellicle status lint: %v\n", err)
		return 1
	}
	for _, o := range append(over, cited...) {
		_, _ = fmt.Fprintln(stdout, o.Line)
	}
	if len(over) > 0 {
		_, _ = fmt.Fprintf(stderr, "pellicle status lint: %d field(s) over render's own length budget\n", len(over))
	}
	if len(cited) > 0 {
		_, _ = fmt.Fprintf(stderr, "pellicle status lint: %d value citation(s) to fix\n", len(cited))
	}
	if len(over)+len(cited) > 0 {
		return 1
	}
	_, _ = fmt.Fprintln(stdout, "pellicle status lint: clean")
	return 0
}
