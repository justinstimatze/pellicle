package install

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const existing = `{
  "model": "opus",
  "hooks": {
    "Stop": [{"hooks": [{"type": "command", "command": "wrapper -- '/x/status-fallback.sh'"}]}],
    "PreToolUse": [{"matcher": "Edit", "hooks": [{"type": "command", "command": "other-tool"}]}]
  },
  "env": {"A": "1"}
}`

func TestApplyAddsOnlyMissingAndKeepsTheRest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	want := Hooks("/bin/it's pellicle")
	added, err := Apply(path, want, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != len(want)-1 {
		t.Fatalf("added %d, want %d (Stop was already wired)", len(added), len(want)-1)
	}
	b, _ := os.ReadFile(path)
	s := string(b)
	for _, frag := range []string{`"model": "opus"`, `"other-tool"`, `wrapper -- '/x/status-fallback.sh'`, `"A": "1"`, `values inject`, `'/bin/it'\\''s pellicle' hook bash-gate"`, `"matcher": "Edit|Write"`} {
		if !strings.Contains(s, frag) {
			t.Errorf("missing %q in\n%s", frag, s)
		}
	}
	if strings.Index(s, `"model"`) > strings.Index(s, `"hooks"`) || strings.Index(s, `"hooks"`) > strings.Index(s, `"env"`) {
		t.Error("top-level key order changed")
	}
	if _, err := os.Stat(path + ".bak-pellicle-" + time.Unix(0, 0).Format("20060102-150405")); err != nil {
		t.Error("no backup:", err)
	}
	again, err := Apply(path, want, time.Unix(1, 0))
	if err != nil || len(again) != 0 {
		t.Fatalf("second run added %d, err %v", len(again), err)
	}
}

func TestMissingFileAndBrokenFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "settings.json")
	added, err := Apply(path, Hooks("/b/pellicle"), time.Now())
	if err != nil || len(added) != 6 {
		t.Fatalf("added %d err %v", len(added), err)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(bad, Hooks("/b/pellicle"), time.Now()); err == nil {
		t.Fatal("changed a file that does not parse")
	}
	if b, _ := os.ReadFile(bad); string(b) != "{nope" {
		t.Fatal("broken file was modified")
	}
}

func TestApplyWritesThroughSymlinkKeepsModeAndAcceptsNullHooks(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles", "settings.json")
	if err := os.MkdirAll(filepath.Dir(real), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, []byte(`{"hooks": null}`), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "settings.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if added, err := Apply(link, Hooks("/b/pellicle"), time.Now()); err != nil || len(added) != 6 {
		t.Fatalf("added %d err %v", len(added), err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink replaced by a regular file")
	}
	fi, err := os.Stat(real)
	if err != nil || fi.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v err %v", fi.Mode().Perm(), err)
	}
	if got, err := Plan(link, Hooks("/b/pellicle")); err != nil || len(got) != 0 {
		t.Fatalf("target not updated: %d missing, err %v", len(got), err)
	}
}

func TestHandWrappedNewFormIsLeftAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	body := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"nice -n5 /opt/p/pellicle hook stop"}]}]}}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	added, err := Apply(path, Hooks("/b/pellicle"), time.Now())
	if err != nil || len(added) != 5 {
		t.Fatalf("added %d err %v", len(added), err)
	}
	for _, h := range added {
		if h.Name == "stop" {
			t.Fatal("re-added a wired hook")
		}
	}
}

func writeSettings(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(body), 0o640); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheckClassifiesWiredLegacyMissing(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "status-reminder.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "gone", "status-fallback.sh")
	path := writeSettings(t, `{"hooks":{
	  "Stop":[{"hooks":[{"type":"command","command":"'`+gone+`' 2>/dev/null || true"}]}],
	  "UserPromptSubmit":[{"hooks":[{"type":"command","command":"`+script+` 2>/dev/null || true"}]}],
	  "PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"/b/pellicle hook bash-gate"}]}]}}`)
	got, err := Check(path, Hooks("/b/pellicle"))
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]State{}
	for _, s := range got {
		byName[s.Hook.Name] = s
	}
	if s := byName["stop"]; !s.Legacy || s.Path != gone || s.Exists {
		t.Errorf("stop: %+v", s)
	}
	if s := byName["prompt"]; !s.Legacy || s.Path != script || !s.Exists {
		t.Errorf("prompt: %+v", s)
	}
	if s := byName["bash-gate"]; !s.Wired || s.Legacy {
		t.Errorf("bash-gate: %+v", s)
	}
	if s := byName["tool-count"]; s.Wired || s.Legacy {
		t.Errorf("tool-count should be missing: %+v", s)
	}
}

func TestRemoveOnlyExactCommands(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	want := Hooks("/b/pellicle")
	if err := os.WriteFile(path, []byte(`{"model":"opus","hooks":{"PostToolUse":[{"hooks":[{"type":"command","command":"keep-me"}]}],"Stop":[{"hooks":[{"type":"command","command":"/b/pellicle hook stop --x"}]}]}}`), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(path, want, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	dry, err := Remove(path, want, time.Unix(1, 0), true)
	if err != nil || len(dry) != 5 {
		t.Fatalf("dry removed %d err %v", len(dry), err)
	}
	if again, _ := Plan(path, want); len(again) != 0 {
		t.Fatal("dry run changed the file")
	}
	removed, err := Remove(path, want, time.Unix(2, 0), false)
	if err != nil {
		t.Fatal(err)
	}
	// The hand-wrapped Stop entry ("--x") already counts as wired, so install
	// added 5 and uninstall removes those 5, not the hand-wrapped one.
	if len(removed) != 5 {
		t.Fatalf("removed %d, want 5", len(removed))
	}
	b, _ := os.ReadFile(path)
	s := string(b)
	for _, frag := range []string{`"model": "opus"`, `keep-me`, `hook stop --x`} {
		if !strings.Contains(s, frag) {
			t.Errorf("lost %q in\n%s", frag, s)
		}
	}
	if strings.Contains(s, "values inject") || strings.Contains(s, "bash-gate") || strings.Contains(s, "SessionStart") {
		t.Errorf("not removed:\n%s", s)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	if _, err := os.Stat(path + ".bak-pellicle-" + time.Unix(2, 0).Format("20060102-150405")); err != nil {
		t.Error("no backup:", err)
	}
	if none, err := Remove(path, want, time.Now(), false); err != nil || len(none) != 0 {
		t.Fatalf("second remove: %d %v", len(none), err)
	}
}

func TestRemoveKeepsSiblingHooksInAGroupAndFollowsSymlinks(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.json")
	cmd := Hooks("/b/pellicle")[1].Command
	if err := os.WriteFile(real, []byte(`{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"other"},{"type":"command","command":`+quoteJSON(cmd)+`}],"timeout":5}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if got, err := Remove(link, Hooks("/b/pellicle"), time.Now(), false); err != nil || len(got) != 1 {
		t.Fatalf("removed %d err %v", len(got), err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink replaced")
	}
	b, _ := os.ReadFile(real)
	if !strings.Contains(string(b), `"other"`) || !strings.Contains(string(b), `"timeout": 5`) || strings.Contains(string(b), "hook stop") {
		t.Errorf("got\n%s", b)
	}
}

func TestRemoveRefusesBrokenFile(t *testing.T) {
	path := writeSettings(t, `{nope`)
	if _, err := Remove(path, Hooks("/b/pellicle"), time.Now(), false); err == nil {
		t.Fatal("changed a file that does not parse")
	}
}

func quoteJSON(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestAnotherToolsHookStopIsNotPellicles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"othertool hook stop"}]}],
	  "UserPromptSubmit":[{"hooks":[{"type":"command","command":"wrap -- '/x/go/bin/pellicle hook prompt'"}]}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	missing, err := Plan(path, Hooks("/b/pellicle"))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, h := range missing {
		names[h.Name] = true
	}
	if !names["stop"] || names["prompt"] {
		t.Fatalf("missing %v: want stop missing (other tool's) and prompt present (wrapped pellicle)", names)
	}
}

func TestHooksSwitch(t *testing.T) {
	const on, off = `{"disableAllHooks":false}`, `{"disableAllHooks":true}`
	cases := []struct {
		name                 string
		user, local, project string // file bodies; empty means no file
		off                  bool
		by                   string // "user", "local", "project" or ""
		userOff, oldDiff     bool
		loses                int
	}{
		{name: "nothing set"},
		{name: "files without the key", user: `{"hooks":{}}`, project: `{}`},
		{name: "user off", user: off, off: true, by: "user", userOff: true},
		{name: "user on", user: on, by: "user"},
		{name: "project off, user silent", project: off, off: true, by: "project"},
		{name: "user on wins over project off", user: on, project: off, by: "user", oldDiff: true, loses: 1},
		{name: "user off wins over project on", user: off, project: on, off: true, by: "user", userOff: true, oldDiff: true, loses: 1},
		{name: "user and project agree", user: off, project: off, off: true, by: "user", userOff: true},
		{name: "local on wins over user off", user: off, local: on, by: "local", userOff: true, loses: 1},
		{name: "local off wins over user on", user: on, local: off, off: true, by: "local", loses: 1},
		{name: "local off wins over both", user: on, local: off, project: on, off: true, by: "local", loses: 2},
		{name: "not a boolean", user: `{"disableAllHooks":"yes"}`},
		{name: "does not parse", user: `{nope`, project: off, off: true, by: "project"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home, proj := t.TempDir(), t.TempDir()
			paths := map[string]string{
				"user":    filepath.Join(home, "settings.json"),
				"local":   filepath.Join(proj, ".claude", "settings.local.json"),
				"project": filepath.Join(proj, ".claude", "settings.json"),
			}
			if err := os.Mkdir(filepath.Join(proj, ".claude"), 0o700); err != nil {
				t.Fatal(err)
			}
			for k, body := range map[string]string{"user": c.user, "local": c.local, "project": c.project} {
				if body == "" {
					continue
				}
				if err := os.WriteFile(paths[k], []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			s := HooksSwitch(paths["user"], proj)
			if s.Off != c.off || s.By != paths[c.by] || s.User != (c.by == "user") || s.UserOff != c.userOff || s.OldDiff != c.oldDiff || len(s.Loses) != c.loses {
				t.Fatalf("got %+v", s)
			}
		})
	}
}

// In the home directory the project's .claude/settings.json is the user
// settings file; it must not be read twice as two layers.
func TestHooksSwitchInTheHomeDirectory(t *testing.T) {
	home := t.TempDir()
	user := filepath.Join(home, ".claude", "settings.json")
	if err := os.Mkdir(filepath.Dir(user), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(user, []byte(`{"disableAllHooks":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := HooksSwitch(user, home)
	if !s.Off || !s.User || s.OldDiff || len(s.Loses) != 0 {
		t.Fatalf("got %+v", s)
	}
}
