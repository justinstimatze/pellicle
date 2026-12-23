// Package install merges pellicle's hooks into a Claude Code settings file,
// checks them, and removes them. Install only ever adds: an event that
// already runs a hook naming the same `hook <name>` (or the old script of
// that name, or `values inject`) is left as it is, so a hand-wrapped entry
// survives. Uninstall only removes entries whose command is exactly what
// install would write. Every other byte of meaning in the file is kept, in
// order.
package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Hook is one entry pellicle wants in settings.
type Hook struct {
	Event   string // e.g. "Stop"
	Matcher string // "" for none
	Name    string // short name, as `pellicle hook <name>`; "values inject" for the values hook
	Marker  string // substring that identifies the new form in an existing command
	Legacy  string // script name of the pre-binary form, "" if none
	Command string
}

// Hooks lists pellicle's hooks for the pellicle binary at bin.
func Hooks(bin string) []Hook {
	h := func(event, matcher, name, legacy string) Hook {
		return Hook{event, matcher, name, newForm("hook " + name), legacy, shellQuote(bin) + " hook " + name}
	}
	return []Hook{
		{"SessionStart", "", "values inject", newForm("values inject"), "", shellQuote(bin) + " values inject"},
		h("Stop", "", "stop", "status-fallback.sh"),
		h("UserPromptSubmit", "", "prompt", "status-reminder.sh"),
		h("PreToolUse", "Bash", "bash-gate", "status-risk-gate.sh"),
		h("PostToolUse", "", "tool-count", "status-tool-count.sh"),
		h("PostToolUse", "Edit|Write", "content-gate", "status-content-gate.sh"),
	}
}

// newForm matches pellicle's own binary running sub, so another tool's
// "hook stop" in the same event never counts as pellicle's.
func newForm(sub string) string {
	return `pellicle[^\s'"/]*'?\s+` + regexp.QuoteMeta(sub) + `(['"\s;]|$)`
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
		if !hasRe(groups, h.Marker) && (h.Legacy == "" || !has(groups, h.Legacy)) {
			missing = append(missing, h)
		}
	}
	return missing, nil
}

// Apply adds the missing hooks to settings at path, keeping a timestamped
// backup of the old file, and writes atomically. It returns what it added.
func Apply(path string, want []Hook, now time.Time) ([]Hook, error) {
	path = resolve(path)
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
	if err := write(path, root, now); err != nil {
		return nil, err
	}
	return missing, nil
}

// Remove deletes the entries whose command is exactly a wanted hook's
// command, never a hand-wrapped one, keeping a backup like Apply. A group
// left with no hooks is dropped, and so is an event left with no groups. With
// dry set it only reports. It returns what it removed (or would remove).
func Remove(path string, want []Hook, now time.Time, dry bool) ([]Hook, error) {
	path = resolve(path)
	root, err := read(path)
	if err != nil {
		return nil, err
	}
	hooks, err := child(root, "hooks")
	if err != nil {
		return nil, err
	}
	var removed []Hook
	for _, h := range want {
		groups, err := events(hooks, h.Event)
		if err != nil {
			return nil, err
		}
		var kept []json.RawMessage
		hit := false
		for _, g := range groups {
			ng, n, err := dropCommand(g, h.Command)
			if err != nil {
				return nil, err
			}
			if n > 0 {
				hit = true
			}
			if ng != nil {
				kept = append(kept, ng)
			}
		}
		if !hit {
			continue
		}
		removed = append(removed, h)
		if len(kept) == 0 {
			hooks.del(h.Event)
		} else {
			hooks.set(h.Event, encode(kept))
		}
	}
	if dry || len(removed) == 0 {
		return removed, nil
	}
	root.set("hooks", encode(hooks))
	if err := write(path, root, now); err != nil {
		return nil, err
	}
	return removed, nil
}

// dropCommand removes hooks running exactly command from one group. It
// returns the group to keep (nil when nothing is left in it) and how many it
// dropped; a group it did not touch comes back byte for byte.
func dropCommand(g json.RawMessage, command string) (json.RawMessage, int, error) {
	var o object
	if json.Unmarshal(g, &o) != nil {
		return g, 0, nil // not an object we understand: leave it alone
	}
	raw, ok := o.get("hooks")
	if !ok {
		return g, 0, nil
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		return g, 0, nil
	}
	var keep []json.RawMessage
	for _, h := range list {
		var c struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(h, &c) == nil && c.Command == command {
			continue
		}
		keep = append(keep, h)
	}
	n := len(list) - len(keep)
	if n == 0 {
		return g, 0, nil
	}
	if len(keep) == 0 {
		return nil, n, nil
	}
	o.set("hooks", encode(keep))
	return encode(o), n, nil
}

// resolve writes through a symlink to its target, so dotfile managers keep
// working.
func resolve(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

// write indents root, keeps a timestamped backup of the old file, and writes
// atomically, keeping the file's mode.
func write(path string, root *object, now time.Time) error {
	raw := encode(root)
	var out bytes.Buffer
	if err := json.Indent(&out, raw, "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	if old, err := os.ReadFile(path); err == nil {
		if err := os.WriteFile(fmt.Sprintf("%s.bak-pellicle-%s", path, now.Format("20060102-150405")), old, 0o600); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*.json")
	if err != nil {
		return err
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
	}
	return werr
}

// State is how one hook stands in a settings file.
type State struct {
	Hook   Hook
	Wired  bool   // the new `hook <name>` form is present
	Legacy bool   // only the old script form is present
	Path   string // legacy script path, as the command names it
	Exists bool   // that path exists
}

// Check reports where each wanted hook stands in the settings at path. A
// missing file leaves every hook missing.
func Check(path string, want []Hook) ([]State, error) {
	root, err := read(resolve(path))
	if err != nil {
		return nil, err
	}
	hooks, err := child(root, "hooks")
	if err != nil {
		return nil, err
	}
	var out []State
	for _, h := range want {
		groups, err := events(hooks, h.Event)
		if err != nil {
			return nil, err
		}
		st := State{Hook: h}
		switch {
		case hasRe(groups, h.Marker):
			st.Wired = true
		case h.Legacy != "" && has(groups, h.Legacy):
			st.Legacy = true
			st.Path = legacyPath(groups, h.Legacy)
			_, err := os.Stat(st.Path)
			st.Exists = st.Path != "" && err == nil
		}
		out = append(out, st)
	}
	return out, nil
}

// legacyPath finds the script path in the first command that names script:
// the whitespace- or quote-delimited token ending in its name.
func legacyPath(groups []json.RawMessage, script string) string {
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
			i := strings.Index(h.Command, script)
			if i < 0 {
				continue
			}
			end := i + len(script)
			start := strings.LastIndexAny(h.Command[:i], " \t'\"=") + 1
			p := h.Command[start:end]
			if strings.HasPrefix(p, "~/") {
				if home, err := os.UserHomeDir(); err == nil {
					p = filepath.Join(home, p[2:])
				}
			}
			return p
		}
	}
	return ""
}

// encode marshals without HTML escaping, so the person's own commands come
// back byte for byte.
func encode(v any) json.RawMessage {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v) // only values that came from JSON or plain structs: cannot fail
	return bytes.TrimRight(b.Bytes(), "\n")
}

func hasRe(groups []json.RawMessage, pattern string) bool {
	re := regexp.MustCompile(pattern)
	return anyCommand(groups, re.MatchString)
}

func has(groups []json.RawMessage, marker string) bool {
	return anyCommand(groups, func(c string) bool { return strings.Contains(c, marker) })
}

func anyCommand(groups []json.RawMessage, match func(string) bool) bool {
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
			if match(h.Command) {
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

func (o *object) del(k string) {
	for i, key := range o.keys {
		if key == k {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			o.vals = append(o.vals[:i], o.vals[i+1:]...)
			return
		}
	}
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

// Switch is where Claude Code's `disableAllHooks` setting stands for one
// project: whether hooks are off there, which file decides, and the files
// that say the opposite and lose.
type Switch struct {
	Off      bool     // hooks are turned off in this project
	By       string   // the settings file that decides; empty when none sets it
	User     bool     // By is the user settings file, so every project is affected
	Loses    []string // files that set the opposite value and are overridden
	OldDiff  bool     // Claude Code before 2.1.353 decides the other way
	UserOff  bool     // the user settings file sets it true, whoever decides here
	UserFile string   // the user settings file that was read
}

// HooksSwitch reads `disableAllHooks` from the user settings file and from
// the project's .claude/settings.local.json and .claude/settings.json. Since
// Claude Code 2.1.353 the order is: settings.local.json, then user settings,
// then the project's settings.json. Before that, the project's settings.json
// came ahead of user settings; OldDiff marks the cases where that changes
// the answer. Managed settings are not read. A file that is missing, does
// not parse, or holds a non-boolean value counts as not setting it.
func HooksSwitch(user, projectDir string) Switch {
	user = resolve(user)
	get := func(path string) (bool, bool) {
		if path == "" {
			return false, false
		}
		root, err := read(path)
		if err != nil {
			return false, false
		}
		raw, ok := root.get("disableAllHooks")
		if !ok {
			return false, false
		}
		var v bool
		if json.Unmarshal(raw, &v) != nil {
			return false, false
		}
		return v, true
	}
	projectFile := func(name string) string {
		if projectDir == "" {
			return ""
		}
		p := filepath.Join(projectDir, ".claude", name)
		// In the home directory this is the user settings file itself.
		if a, err := os.Stat(p); err == nil {
			if b, err := os.Stat(user); err == nil && os.SameFile(a, b) {
				return ""
			}
		}
		return p
	}
	type layer struct {
		path string
		off  bool
		set  bool
	}
	local := layer{path: projectFile("settings.local.json")}
	usr := layer{path: user}
	proj := layer{path: projectFile("settings.json")}
	local.off, local.set = get(local.path)
	usr.off, usr.set = get(usr.path)
	proj.off, proj.set = get(proj.path)

	s := Switch{UserOff: usr.set && usr.off, UserFile: user}
	for _, l := range []layer{local, usr, proj} {
		switch {
		case !l.set:
		case s.By == "":
			s.Off, s.By, s.User = l.off, l.path, l.path == usr.path
		case l.off != s.Off:
			s.Loses = append(s.Loses, l.path)
		}
	}
	// The old order only differs when user settings decide and the project's
	// settings.json says the opposite.
	s.OldDiff = s.User && proj.set && proj.off != usr.off
	return s
}
