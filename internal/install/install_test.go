package install

import (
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
	want := Hooks("/repo it's", "/bin/pellicle")
	added, err := Apply(path, want, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != len(want)-1 {
		t.Fatalf("added %d, want %d (Stop was already wired)", len(added), len(want)-1)
	}
	b, _ := os.ReadFile(path)
	s := string(b)
	for _, frag := range []string{`"model": "opus"`, `"other-tool"`, `wrapper -- '/x/status-fallback.sh'`, `"A": "1"`, `values inject`, `'/repo it'\\''s/status-risk-gate.sh' 2>/dev/null || true`, `"matcher": "Edit|Write"`} {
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
	added, err := Apply(path, Hooks("/r", "/b"), time.Now())
	if err != nil || len(added) != 6 {
		t.Fatalf("added %d err %v", len(added), err)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(bad, Hooks("/r", "/b"), time.Now()); err == nil {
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
	if added, err := Apply(link, Hooks("/r", "/b"), time.Now()); err != nil || len(added) != 6 {
		t.Fatalf("added %d err %v", len(added), err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink replaced by a regular file")
	}
	fi, err := os.Stat(real)
	if err != nil || fi.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v err %v", fi.Mode().Perm(), err)
	}
	if got, err := Plan(link, Hooks("/r", "/b")); err != nil || len(got) != 0 {
		t.Fatalf("target not updated: %d missing, err %v", len(got), err)
	}
}
