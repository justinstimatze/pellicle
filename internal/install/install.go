// Package install merges pellicle's hooks into a Claude Code settings file.
// It only ever adds: an event that already runs a hook naming the same
// script (or `values inject`) is left as it is, so a hand-wrapped
// entry survives. Every other byte of meaning in the file is kept, in order.
package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Hook is one entry pellicle wants in settings.
type Hook struct {
	Event   string // e.g. "Stop"
	Matcher string // "" for none
	Marker  string // substring that identifies it in an existing command
	Command string
}

// Hooks lists pellicle's hooks for a checkout at dir and the pellicle
// binary at bin. Script hooks are wrapped so a failure never blocks a turn.
func Hooks(dir, bin string) []Hook {
	script := func(event, matcher, name string) Hook {
		return Hook{event, matcher, name, shellQuote(filepath.Join(dir, name)) + " 2>/dev/null || true"}
	}
	return []Hook{
		{"SessionStart", "", "values inject", shellQuote(bin) + " values inject"},
		script("Stop", "", "status-fallback.sh"),
		script("UserPromptSubmit", "", "status-reminder.sh"),
		script("PreToolUse", "Bash", "status-risk-gate.sh"),
		script("PostToolUse", "", "status-tool-count.sh"),
		script("PostToolUse", "Edit|Write", "status-content-gate.sh"),
	}
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// Plan reads settings at path and returns the hooks it lacks. A missing
// file lacks them all.
func Plan(path string, want []Hook) ([]Hook, error) {
	root, err := read(path)
	if err != nil {
		return nil, err
	}
	hooks, err := child(root, "hooks")
	if err != nil {
		return nil, err
	}
	var missing []Hook
	for _, h := range want {
		groups, err := events(hooks, h.Event)
		if err != nil {
			return nil, err
		}
		if !has(groups, h.Marker) {
			missing = append(missing, h)
		}
	}
	return missing, nil
}

// Apply adds the missing hooks to settings at path, keeping a timestamped
// backup of the old file, and writes atomically. It returns what it added.
func Apply(path string, want []Hook, now time.Time) ([]Hook, error) {
	// Write through a symlink to its target, so dotfile managers keep working.
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	missing, err := Plan(path, want)
	if err != nil || len(missing) == 0 {
		return nil, err
	}
	root, err := read(path)
	if err != nil {
		return nil, err
	}
	hooks, err := child(root, "hooks")
	if err != nil {
		return nil, err
	}
	for _, h := range missing {
		groups, err := events(hooks, h.Event)
		if err != nil {
			return nil, err
		}
		type cmd struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		}
		type group struct {
			Matcher string `json:"matcher,omitempty"`
			Hooks   []cmd  `json:"hooks"`
		}
		groups = append(groups, encode(group{h.Matcher, []cmd{{"command", h.Command}}}))
		hooks.set(h.Event, encode(groups))
	}
	root.set("hooks", encode(hooks))
	raw := encode(root)
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	if old, err := os.ReadFile(path); err == nil {
		if err := os.WriteFile(fmt.Sprintf("%s.bak-pellicle-%s", path, now.Format("20060102-150405")), old, 0o600); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*.json")
	if err != nil {
		return nil, err
	}
	_, werr := tmp.Write(out.Bytes())
	if cerr := tmp.Close(); werr == nil {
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
		return nil, werr
	}
	return missing, nil
}

// encode marshals without HTML escaping, so "2>/dev/null" stays readable
// and the person's own commands come back byte for byte.
func encode(v any) json.RawMessage {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v) // only values that came from JSON or plain structs: cannot fail
	return bytes.TrimRight(b.Bytes(), "\n")
}

func has(groups []json.RawMessage, marker string) bool {
	for _, g := range groups {
		var v struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		}
		if json.Unmarshal(g, &v) != nil {
			continue
		}
		for _, h := range v.Hooks {
			if strings.Contains(h.Command, marker) {
				return true
			}
		}
	}
	return false
}

func read(path string) (*object, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) || len(bytes.TrimSpace(b)) == 0 && err == nil {
		return &object{}, nil
	}
	if err != nil {
		return nil, err
	}
	var o object
	if err := json.Unmarshal(b, &o); err != nil {
		return nil, fmt.Errorf("%s does not parse, not changed: %w", path, err)
	}
	return &o, nil
}

func child(o *object, key string) (*object, error) {
	c := &object{}
	if raw, ok := o.get(key); ok && string(bytes.TrimSpace(raw)) != "null" {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, fmt.Errorf("settings %q is not an object: %w", key, err)
		}
	}
	return c, nil
}

func events(hooks *object, event string) ([]json.RawMessage, error) {
	var groups []json.RawMessage
	if raw, ok := hooks.get(event); ok && string(bytes.TrimSpace(raw)) != "null" {
		if err := json.Unmarshal(raw, &groups); err != nil {
			return nil, fmt.Errorf("settings hooks.%s is not a list: %w", event, err)
		}
	}
	return groups, nil
}

// object is a JSON object that keeps its keys in file order.
type object struct {
	keys []string
	vals []json.RawMessage
}

func (o *object) get(k string) (json.RawMessage, bool) {
	for i, key := range o.keys {
		if key == k {
			return o.vals[i], true
		}
	}
	return nil, false
}

func (o *object) set(k string, v json.RawMessage) {
	for i, key := range o.keys {
		if key == k {
			o.vals[i] = v
			return
		}
	}
	o.keys, o.vals = append(o.keys, k), append(o.vals, v)
}

func (o *object) UnmarshalJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return fmt.Errorf("not a JSON object")
	}
	for d.More() {
		t, err := d.Token()
		if err != nil {
			return err
		}
		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return err
		}
		o.set(t.(string), v)
	}
	_, err := d.Token()
	return err
}

func (o object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(encode(k))
		b.WriteByte(':')
		b.Write(o.vals[i])
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}
