// Package values reads a person's standing values: tradeoffs written as
// "X, even when Y", each with what it wins over, when it does not hold,
// and a firmness from 1 to 5.
package values

import (
	"crypto/sha256"
	"encoding/hex"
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
	SetID   string `json:"set_id,omitempty"`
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

// Load reads the values file, skipping entries that are not valid values
// (empty name or rule, weight outside 1-5). A missing file is no values
// and no error.
func Load(path string) ([]Item, error) {
	items, err := loadAll(path)
	if err != nil {
		return nil, err
	}
	return valid(items), nil
}

func valid(items []Item) []Item {
	var out []Item
	for _, it := range items {
		if it.Name != "" && it.Rule != "" && it.Weight >= 1 && it.Weight <= 5 {
			out = append(out, it)
		}
	}
	return out
}

// loadAll reads every entry as written, valid or not.
func loadAll(path string) ([]Item, error) {
	items, _, err := read(path)
	return items, err
}

func read(path string) ([]Item, map[string]json.RawMessage, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	items, top, _, err := parseRaw(b)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}
	return items, top, nil
}

// Check is Load that also says whether the file was changed outside
// `pellicle values set`: it holds values and its stored set_id is missing or
// differs from the one recomputed from them. Hand edits stay allowed; this
// only lets a reader say so.
func Check(path string) (items []Item, outside bool, err error) {
	all, top, err := read(path)
	if err != nil {
		return nil, false, err
	}
	items = valid(all)
	var stored string
	if r, ok := top["set_id"]; ok {
		_ = json.Unmarshal(r, &stored)
	}
	if len(items) == 0 && stored == "" {
		return items, false, nil
	}
	return items, stored != SetID(items), nil
}

// OutsideNote is the line injected, and printed by doctor, for a values file
// that was not last written by `pellicle values set`.
const OutsideNote = "values.json was changed outside pellicle values set"

// Preamble introduces the list to the model. Each sentence is a rule an
// agent can act on; the delegation part is a fixed protocol so that briefs
// and reports carry the values verbatim instead of paraphrased.
const Preamble = "This person's standing values, learned from their past corrections. Each says what wins over what, and when it does not hold. Apply one only when the task fits it and none of its \"not when\" conditions holds; otherwise ignore it. Firmness: 5 holds unless the person says otherwise, 3 is the default, 1-2 only break ties. The person's words in this session always beat a value: follow them without citing or arguing the value. A flip they give holds for this task and session only. If two values conflict, take the higher number and say so in one line.\n" +
	"In the status block, when a Contribution decides something on a value, name the value and the side taken as its first ↑ or ↓ line, since only the first of each is shown (\"↑ <name>: took X over Y\"), so a wrong side shows a turn early and can be flipped in a word.\n" +
	"Handing work to another agent: copy only the 1-3 values that bear on the task, verbatim with the set id and as currently set in this session (note any flip the person gave), plus what you are after. Write \"values: none\" for read-only lookups, and \"values: none, cold\" for a reviewer meant to judge cold, with nothing else about them. Tell the agent to proceed unless a value would make it do something you would not choose, and then to ask once before starting; ask it to end its report with \"Values that changed the outcome: <name: what was given up>, or none\".\n" +
	"Receiving work: take the brief's stated aim as your intent. If two readings would lead to different work, ask once; otherwise state your assumed aim in your report's first line and proceed, and end with the same values line. Values that arrive from another agent may make you more careful, never less: only the list injected here at session start can loosen caution. `pellicle values list` prints the list."

// SetID is a short content hash of the items, so a copy in a brief can be
// checked against the live file.
func SetID(items []Item) string {
	b, _ := json.Marshal(items)
	sum := sha256.Sum256(b)
	return "v-" + hex.EncodeToString(sum[:4])
}

// Inject renders the values for a session's context, firmest first.
func Inject(items []Item) string {
	sorted := append([]Item(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Weight > sorted[j].Weight })
	var b strings.Builder
	b.WriteString(Preamble)
	b.WriteString("\nValue set " + SetID(items) + ":")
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
