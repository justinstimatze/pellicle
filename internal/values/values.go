// Package values reads a person's standing values: tradeoffs written as
// "X, even when Y", each with what it wins over, when it does not hold,
// and a firmness from 1 to 5.
package values

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Item is one value.
type Item struct {
	Name   string `json:"name"`
	Weight int    `json:"weight"`
	Rule   string `json:"rule"`
	Over   string `json:"over,omitempty"`
	Unless string `json:"unless,omitempty"`
}

// File is the on-disk shape. A bare JSON array of items is also read.
type File struct {
	Version int    `json:"version"`
	Items   []Item `json:"items"`
}

// Path is $PELLICLE_VALUES, else $XDG_DATA_HOME/pellicle/values.json,
// else ~/.local/share/pellicle/values.json.
func Path() string {
	if p := os.Getenv("PELLICLE_VALUES"); p != "" {
		return p
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "pellicle", "values.json")
}

// Load reads the values file. A missing file is no values and no error.
func Load(path string) ([]Item, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var items []Item
	if t := strings.TrimSpace(string(b)); strings.HasPrefix(t, "[") {
		err = json.Unmarshal(b, &items)
	} else {
		var f File
		err = json.Unmarshal(b, &f)
		items = f.Items
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	valid := items[:0]
	for _, it := range items {
		if it.Name != "" && it.Rule != "" && it.Weight >= 1 && it.Weight <= 5 {
			valid = append(valid, it)
		}
	}
	return valid, nil
}

// Preamble introduces the list to the model.
const Preamble = "This person's working assumptions, learned from corrections they made in earlier sessions. Each says what wins over what, and when it does not hold; the number (1 to 5) is how firmly to hold it when nothing else decides. The person's words in this session win where they differ. When you hand work to another agent, put the values that bear on its task in the brief and ask it to raise any conflict with them before it starts and, in its report, to name each value that decided something and where it traded one away; give none to a reviewer meant to judge cold. When another agent hands you work, look in its brief for what it is after; if that is missing and a tradeoff would change the work, ask it before you start, and report back the same way. `pellicle values list` prints them."

// Inject renders the values for a session's context, firmest first.
func Inject(items []Item) string {
	sorted := append([]Item(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Weight > sorted[j].Weight })
	var b strings.Builder
	b.WriteString(Preamble)
	for _, it := range sorted {
		fmt.Fprintf(&b, "\n- %s (%d/5)", it.Name, it.Weight)
		if it.Over != "" {
			b.WriteString(": wins over " + it.Over)
		}
		if it.Unless != "" {
			b.WriteString("; not when " + it.Unless)
		}
		b.WriteString(". " + it.Rule)
	}
	return b.String()
}
