package values

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Change is one edit request: firmness changes, an addition, rewordings and
// removals, all by name (case-insensitive). Empty Over or Unless in an Edit
// clears that field; a nil pointer leaves it alone.
type Change struct {
	Weights []struct {
		Name   string `json:"name"`
		Weight int    `json:"weight"`
	} `json:"changes,omitempty"`
	Add    *Item    `json:"add,omitempty"`
	Edit   []Edit   `json:"edit,omitempty"`
	Remove []string `json:"remove,omitempty"`
}

// Edit rewords one value.
type Edit struct {
	Name   string  `json:"name"`
	Rename string  `json:"rename,omitempty"`
	Rule   *string `json:"rule,omitempty"`
	Over   *string `json:"over,omitempty"`
	Unless *string `json:"unless,omitempty"`
}

// Result says what an Apply did and the list after it.
type Result struct {
	Done   []string `json:"done"`
	Missed []string `json:"no_such_value,omitempty"`
	SetID  string   `json:"set_id"`
	Items  []Item   `json:"items"`
}

func clamp(w int) int { return max(1, min(5, w)) }

// Apply edits the list in memory. It never errors on an unknown name: the
// name is reported in Missed and the rest still applies.
func Apply(items []Item, c Change) ([]Item, Result) {
	out := append([]Item(nil), items...)
	var r Result
	find := func(n string) int {
		for i, x := range out {
			if strings.EqualFold(x.Name, n) {
				return i
			}
		}
		return -1
	}
	for _, w := range c.Weights {
		i := find(w.Name)
		if i < 0 {
			r.Missed = append(r.Missed, w.Name)
			continue
		}
		if out[i].Weight != clamp(w.Weight) {
			out[i].Weight = clamp(w.Weight)
			r.Done = append(r.Done, fmt.Sprintf("%s: now %d/5", out[i].Name, out[i].Weight))
		}
	}
	for _, e := range c.Edit {
		i := find(e.Name)
		if i < 0 {
			r.Missed = append(r.Missed, e.Name)
			continue
		}
		if j := find(e.Rename); e.Rename != "" && j >= 0 && j != i {
			r.Missed = append(r.Missed, e.Rename+" (rename refused: already in the list)")
			continue
		}
		x := &out[i]
		was := x.Name
		if e.Rename != "" {
			x.Name = e.Rename
		}
		if e.Rule != nil && *e.Rule != "" {
			x.Rule = *e.Rule
		}
		if e.Over != nil {
			x.Over = *e.Over
		}
		if e.Unless != nil {
			x.Unless = *e.Unless
		}
		r.Done = append(r.Done, "edited "+was)
	}
	for _, n := range c.Remove {
		i := find(n)
		if i < 0 {
			r.Missed = append(r.Missed, n)
			continue
		}
		r.Done = append(r.Done, "removed "+out[i].Name)
		out = append(out[:i], out[i+1:]...)
	}
	if a := c.Add; a != nil && a.Name != "" && a.Rule != "" {
		if find(a.Name) >= 0 {
			r.Missed = append(r.Missed, a.Name+" (already in the list)")
		} else {
			it := *a
			it.Weight = clamp(it.Weight)
			out = append(out, it)
			r.Done = append(r.Done, "added "+it.Name)
		}
	}
	r.Items, r.SetID = out, SetID(out)
	return out, r
}

// Update applies c to the file at path under an exclusive lock on a sidecar
// file, and writes the result atomically (temp file in the same directory,
// then rename), so concurrent sessions never lose each other's edits and a
// reader never sees half a file. A file that exists but does not parse is
// never overwritten. Symlinks are followed, so the real file is replaced.
func Update(path string, c Change) (Result, error) {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Result{}, err
	}
	unlock, err := lock(path + ".lock")
	if err != nil {
		return Result{}, err
	}
	defer unlock()
	// Every entry as written: one this version cannot use is kept, never dropped.
	items, err := loadAll(path)
	if err != nil {
		return Result{}, fmt.Errorf("not changed: %w", err)
	}
	next, r := Apply(items, c)
	r.Items = valid(next)
	r.SetID = SetID(r.Items)
	if len(r.Done) == 0 {
		return r, nil
	}
	b, err := json.MarshalIndent(File{Version: 1, SetID: r.SetID, Items: next}, "", " ")
	if err != nil {
		return Result{}, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".values-*.json")
	if err != nil {
		return Result{}, err
	}
	_, werr := tmp.Write(append(b, '\n'))
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp.Name(), 0o600)
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), path)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name()) // best effort: the write already failed
		return Result{}, werr
	}
	return r, nil
}
