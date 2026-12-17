package values

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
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
	out, _, r := apply(items, c)
	return out, r
}

// apply is Apply that also says, for each item of the result, which item of
// the input it came from (-1 for an added one).
func apply(items []Item, c Change) ([]Item, []int, Result) {
	out := append([]Item(nil), items...)
	from := make([]int, len(out))
	for i := range from {
		from[i] = i
	}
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
		from = append(from[:i], from[i+1:]...)
	}
	if a := c.Add; a != nil && a.Name != "" && a.Rule != "" {
		if find(a.Name) >= 0 {
			r.Missed = append(r.Missed, a.Name+" (already in the list)")
		} else {
			it := *a
			it.Weight = clamp(it.Weight)
			out = append(out, it)
			from = append(from, -1)
			r.Done = append(r.Done, "added "+it.Name)
		}
	}
	r.Items, r.SetID = out, SetID(out)
	return out, from, r
}

// Update applies c to the file at path under an exclusive lock on a sidecar
// file, and writes the result atomically (temp file in the same directory,
// then rename), so concurrent sessions never lose each other's edits and a
// reader never sees half a file. The file it replaces is kept beside it as
// values.json.bak. A file that exists but does not parse is never
// overwritten. Fields this version does not know, on the file or on a value,
// are kept as written. Symlinks are followed, so the real file is replaced.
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
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return Result{}, fmt.Errorf("not changed: %w", err)
	}
	// Every entry as written: one this version cannot use is kept, never dropped.
	items, top, raws, err := parseRaw(old)
	if err != nil {
		return Result{}, fmt.Errorf("not changed: %s: %w", path, err)
	}
	next, from, r := apply(items, c)
	r.Items = valid(next)
	r.SetID = SetID(r.Items)
	if len(r.Done) == 0 {
		return r, nil
	}
	b, err := render(next, from, top, raws, r.SetID)
	if err != nil {
		return Result{}, err
	}
	if fi, err := os.Stat(path); err == nil {
		if err := writeAtomic(path+BackupSuffix, old, fi.Mode().Perm()); err != nil {
			return Result{}, fmt.Errorf("not changed: keeping %s: %w", path+BackupSuffix, err)
		}
	}
	if err := writeAtomic(path, b, 0o600); err != nil {
		return Result{}, err
	}
	return r, nil
}

// BackupSuffix names the previous copy of the values file: values.json.bak.
const BackupSuffix = ".bak"

// parseRaw reads the file's bytes as items plus everything else in them: the
// top-level fields and each item's raw object. Empty input is no values. A
// bare array of items has no top-level fields.
func parseRaw(b []byte) (items []Item, top map[string]json.RawMessage, raws []json.RawMessage, err error) {
	if len(bytes.TrimSpace(b)) == 0 {
		return nil, nil, nil, nil
	}
	if bytes.HasPrefix(bytes.TrimSpace(b), []byte("[")) {
		err = json.Unmarshal(b, &raws)
	} else {
		if err = json.Unmarshal(b, &top); err == nil {
			if r, ok := top["items"]; ok {
				err = json.Unmarshal(r, &raws)
			}
		}
	}
	if err == nil {
		items = make([]Item, len(raws))
		for i, r := range raws {
			if err = json.Unmarshal(r, &items[i]); err != nil {
				break
			}
		}
	}
	return items, top, raws, err
}

// render writes the file: version, set_id and items first, then any other
// top-level field; each item likewise with its own unknown fields kept.
func render(items []Item, from []int, top map[string]json.RawMessage, raws []json.RawMessage, setID string) ([]byte, error) {
	list := make([]json.RawMessage, len(items))
	for i, it := range items {
		var extra map[string]json.RawMessage
		if from[i] >= 0 && from[i] < len(raws) {
			_ = json.Unmarshal(raws[from[i]], &extra)
		}
		b, err := object(extra, [][2]any{{"name", it.Name}, {"weight", it.Weight}, {"rule", it.Rule}, {"over", nonEmpty(it.Over)}, {"unless", nonEmpty(it.Unless)}})
		if err != nil {
			return nil, err
		}
		list[i] = b
	}
	ib, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	b, err := object(top, [][2]any{{"version", 1}, {"set_id", setID}, {"items", json.RawMessage(ib)}})
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, b, "", " "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

func nonEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// object encodes known fields in order (a nil value is left out), then the
// fields of extra that are not among them, sorted by name.
func object(extra map[string]json.RawMessage, known [][2]any) (json.RawMessage, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	n := 0
	put := func(k string, v []byte) {
		if n > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		b.Write(kb)
		b.WriteByte(':')
		b.Write(v)
		n++
	}
	skip := map[string]bool{}
	for _, kv := range known {
		k := kv[0].(string)
		skip[k] = true
		if kv[1] == nil {
			continue
		}
		v, err := json.Marshal(kv[1])
		if err != nil {
			return nil, err
		}
		put(k, v)
	}
	var keys []string
	for k := range extra {
		if !skip[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		put(k, extra[k])
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// writeAtomic writes data to path through a temp file in the same directory
// and a rename.
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".values-*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp.Name(), mode)
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), path)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name()) // best effort: the write already failed
	}
	return werr
}

// Restore puts values.json.bak back as the values file, atomically, keeping
// the file it replaces as the new values.json.bak. It refuses a backup that
// does not parse.
func Restore(path string) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	bak := path + BackupSuffix
	good, err := os.ReadFile(bak)
	if err != nil {
		return fmt.Errorf("nothing to restore: %w", err)
	}
	if _, _, _, err := parseRaw(good); err != nil {
		return fmt.Errorf("%s does not parse, not restored: %w", bak, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	unlock, err := lock(path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	cur, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := writeAtomic(path, good, 0o600); err != nil {
		return err
	}
	if cur != nil {
		return writeAtomic(bak, cur, 0o600)
	}
	return nil
}
