package statusdata

import (
	"fmt"
	"strings"
)

// Field is one free-text string from a StatusData, labelled with its
// location and word budget. `pellicle status lint` reports over-budget
// fields and `pellicle status render` counts them for its header.
type Field struct {
	Label  string
	Text   string
	Budget int
}

// ExtractFields walks d in render's order and returns only the strings render
// shows. A second or later pushing or constraining item is never shown, so it
// gets no field.
func ExtractFields(d StatusData) []Field {
	var out []Field
	for i, s := range d.Context {
		out = append(out, Field{fmt.Sprintf("context[%d]", i), s, MaxFieldWords})
	}
	for i, c := range d.Contributions {
		out = append(out, Field{fmt.Sprintf("contributions[%d].decision", i), c.Decision, MaxFieldWords})
		if len(c.Pushing) > 0 {
			out = append(out, Field{fmt.Sprintf("contributions[%d].pushing[0]", i), c.Pushing[0], MaxFieldWords})
		}
		if len(c.Constraining) > 0 {
			out = append(out, Field{fmt.Sprintf("contributions[%d].constraining[0]", i), c.Constraining[0], MaxFieldWords})
		}
	}
	for i, c := range d.Consequences {
		out = append(out, Field{fmt.Sprintf("consequences[%d].next", i), c.Next, MaxFieldWords})
		out = append(out, Field{fmt.Sprintf("consequences[%d].leads_to", i), c.LeadsTo, MaxFieldWords})
	}
	return out
}

// OverBudget reports a field's word count and whether it exceeds its budget,
// counting words the way render's truncateWords does (strings.Fields).
func OverBudget(f Field) (words int, over bool) {
	n := len(strings.Fields(f.Text))
	return n, n > f.Budget
}
