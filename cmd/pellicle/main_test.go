package main

import (
	"bytes"
	"encoding/json"
	"github.com/justinstimatze/pellicle/internal/hook"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justinstimatze/pellicle/internal/stdin"
	"github.com/justinstimatze/pellicle/internal/values"
)

func setup(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "values.json")
	if err := os.WriteFile(p, []byte(`[{"name":"A","weight":3,"rule":"a."}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func injectFor(t *testing.T, path, skip, cwd string) string {
	t.Helper()
	var out bytes.Buffer
	if err := inject(strings.NewReader(`{"cwd":"`+cwd+`","session_id":"s1"}`), &out, path, skip, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestInjectWritesContextAndLog(t *testing.T) {
	p := setup(t)
	got := injectFor(t, p, "", "/home/x/proj")
	if !strings.Contains(got, `"hookEventName":"SessionStart"`) || !strings.Contains(got, "- A (3/5). a.") {
		t.Fatalf("got %s", got)
	}
	log, _ := os.ReadFile(filepath.Join(filepath.Dir(p), "injected.jsonl"))
	if !strings.Contains(string(log), `"session":"s1"`) {
		t.Fatalf("log %s", log)
	}
}

func TestInjectSkips(t *testing.T) {
	p := setup(t)
	if got := injectFor(t, p, "work:/.cache/", "/home/x/work/repo"); got != "" {
		t.Fatalf("skip list ignored: %s", got)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "off"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := injectFor(t, p, "", "/home/x/proj"); got != "" {
		t.Fatalf("off file ignored: %s", got)
	}
}

func TestRunListSetVersion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "values.json")
	t.Setenv("PELLICLE_VALUES", path)
	if err := os.WriteFile(path, []byte(`[{"name":"Simple","weight":3,"rule":"Keep it small."}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"values", "set"}, strings.NewReader(`{"edit":[{"name":"simple","unless":"asked for an audit"}],"add":{"name":"Pilot","weight":2,"rule":"Pilot first."},"remove":["Nope"]}`), &out, &errb, time.Now()); code != 0 {
		t.Fatalf("set exit %d: %s", code, errb.String())
	}
	var r values.Result
	if err := json.Unmarshal(out.Bytes(), &r); err != nil || len(r.Items) != 2 || r.Items[0].Unless != "asked for an audit" || len(r.Missed) != 1 {
		t.Fatalf("set result %+v %v", r, err)
	}
	out.Reset()
	if code := run([]string{"values", "list", "--json"}, nil, &out, &errb, time.Now()); code != 0 {
		t.Fatal("list --json failed")
	}
	var f values.File
	if err := json.Unmarshal(out.Bytes(), &f); err != nil || f.SetID != r.SetID || len(f.Items) != 2 || !strings.Contains(out.String(), `"path":`) {
		t.Fatalf("list --json %+v %v", f, err)
	}
	out.Reset()
	if code := run([]string{"values", "list"}, nil, &out, &errb, time.Now()); code != 0 || !strings.Contains(out.String(), "Value set "+r.SetID) {
		t.Fatalf("list: %q", out.String())
	}
	if code := run([]string{"values", "set"}, strings.NewReader(`{"remove":["Nope"]}`), &out, &errb, time.Now()); code != 1 {
		t.Fatal("a change that matched nothing exited 0")
	}
	if code := run([]string{"values", "set"}, strings.NewReader("not json"), &out, &errb, time.Now()); code != 2 {
		t.Fatal("bad change accepted")
	}
	if code := run([]string{"--version"}, nil, &out, &errb, time.Now()); code != 0 {
		t.Fatal("--version failed")
	}
	if code := run([]string{"nope"}, nil, &out, &errb, time.Now()); code != 2 {
		t.Fatal("unknown command accepted")
	}
}

func TestInjectNeverFailsOnABrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "values.json")
	t.Setenv("PELLICLE_VALUES", path)
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"values", "inject"}, strings.NewReader(`{"cwd":"/x"}`), &out, &errb, time.Now()); code != 0 || errb.Len() == 0 {
		t.Fatalf("code %d out %q err %q", code, out.String(), errb.String())
	}
	var m struct {
		H struct {
			Event string `json:"hookEventName"`
			Ctx   string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out.Bytes(), &m); err != nil || m.H.Event != "SessionStart" ||
		!strings.Contains(m.H.Ctx, "pellicle: values file unreadable: ") || !strings.Contains(m.H.Ctx, "restore from values.json.bak") {
		t.Fatalf("no visible context for an unreadable file: %q (%v)", out.String(), err)
	}
}

func TestInstallDoctorUninstall(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PELLICLE_VALUES", filepath.Join(dir, "values.json"))
	settings := filepath.Join(dir, "settings.json")
	do := func(args ...string) (int, string) {
		var out, errb bytes.Buffer
		code := run(append(args, "--settings", settings), nil, &out, &errb, time.Now())
		return code, out.String() + errb.String()
	}
	if code, out := do("install", "--dry-run"); code != 0 || strings.Count(out, "would add") != 6 || !strings.Contains(out, "Would add 6 hooks to") {
		t.Fatalf("dry run %d: %s", code, out)
	}
	if _, err := os.Stat(settings); err == nil {
		t.Fatal("dry run wrote the file")
	}
	if code, out := do("doctor"); code != 1 || strings.Count(out, "MISSING") != 6 {
		t.Fatalf("doctor before install %d: %s", code, out)
	}
	if code, out := do("install"); code != 0 || strings.Count(out, "added") != 6 || !strings.Contains(out, "Added 6 hooks to "+settings+" (0 were already there).") || !strings.Contains(out, "Next:") || !strings.Contains(out, "pellicle status render -init") || !strings.Contains(out, "PELLICLE_ALL_PROJECTS=1") || !strings.Contains(out, "pellicle values set") || strings.Contains(out, "2>/dev/null") {
		t.Fatalf("install %d: %s", code, out)
	}
	if code, out := do("install"); code != 0 || !strings.Contains(out, "Added 0 hooks to "+settings+" (6 were already there).") {
		t.Fatalf("second install %d: %s", code, out)
	}
	if code, out := do("doctor"); code != 0 || strings.Count(out, "wired\n") != 6 {
		t.Fatalf("doctor after install %d: %s", code, out)
	}
	if code, out := do("uninstall", "--dry-run"); code != 0 || !strings.Contains(out, "would remove 6") {
		t.Fatalf("uninstall dry run %d: %s", code, out)
	}
	if code, out := do("uninstall"); code != 0 || !strings.Contains(out, "removed 6") {
		t.Fatalf("uninstall %d: %s", code, out)
	}
	if code, out := do("doctor"); code != 1 || strings.Count(out, "MISSING") != 6 {
		t.Fatalf("doctor after uninstall %d: %s", code, out)
	}
}

func TestDoctorReportsOldScriptsAndBrokenValues(t *testing.T) {
	dir := t.TempDir()
	vals := filepath.Join(dir, "values.json")
	t.Setenv("PELLICLE_VALUES", vals)
	if err := os.WriteFile(vals, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(dir, "settings.json")
	gone := filepath.Join(dir, "status-fallback.sh")
	body := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"'` + gone + `' 2>/dev/null || true"}]}]}}`
	if err := os.WriteFile(settings, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	code := run([]string{"doctor", "--settings", settings}, nil, &out, &errb, time.Now())
	if code != 1 || !strings.Contains(out.String(), "old script "+gone+" does not exist") || !strings.Contains(out.String(), "BROKEN   values file") {
		t.Fatalf("doctor %d: %s", code, out.String())
	}
	if err := os.WriteFile(gone, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vals, []byte(`[]`), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	run([]string{"doctor", "--settings", settings}, nil, &out, &errb, time.Now())
	if !strings.Contains(out.String(), "wired through old script "+gone) {
		t.Fatalf("doctor: %s", out.String())
	}
}

func TestStatusAndHookDispatch(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	var out, errb bytes.Buffer
	if code := run([]string{"status", "render", "-init"}, nil, &out, &errb, time.Now()); code != 0 || !strings.Contains(out.String(), "refuses until you do") {
		t.Fatalf("-init %d: %s %s", code, out.String(), errb.String())
	}
	if code := run([]string{"status", "render", "-init"}, nil, &out, &errb, time.Now()); code != 1 {
		t.Fatalf("second -init %d", code)
	}
	out.Reset()
	// The starter is not valid until its REPLACE ME lines are replaced.
	if code := run([]string{"status", "lint"}, nil, &out, &errb, time.Now()); code != 1 || !strings.Contains(out.String(), "error: context[0] still holds the starter text") {
		t.Fatalf("lint %d: %s %s", code, out.String(), errb.String())
	}
	if code := run([]string{"status", "render"}, strings.NewReader(""), &out, &errb, time.Now()); code != 1 {
		t.Fatalf("render of the starter %d", code)
	}
	out.Reset()
	if code := run([]string{"hook", "prompt"}, strings.NewReader(""), &out, &errb, time.Now()); code != 0 || !strings.Contains(out.String(), "UserPromptSubmit") {
		t.Fatalf("hook prompt %d: %s", code, out.String())
	}
	if code := run([]string{"hook", "bogus"}, nil, &out, &errb, time.Now()); code != 1 {
		t.Fatalf("unknown hook %d", code)
	}
}

func TestInjectLogStaysBounded(t *testing.T) {
	p := setup(t)
	logPath := filepath.Join(filepath.Dir(p), "injected.jsonl")
	var big bytes.Buffer
	for i := 0; big.Len() < 3*maxLogBytes; i++ {
		big.WriteString(`{"at":"t","session":"old-` + strings.Repeat("x", 90) + `","cwd":"/c"}` + "\n")
	}
	if err := os.WriteFile(logPath, big.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	injectFor(t, p, "", "/home/x/proj")
	fi, err := os.Stat(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > maxLogBytes {
		t.Errorf("log is %d bytes, want at most %d", fi.Size(), maxLogBytes)
	}
	log, _ := os.ReadFile(logPath)
	if !strings.Contains(string(log), `"session":"s1"`) {
		t.Errorf("newest line lost")
	}
	if !strings.HasPrefix(string(log), "{") {
		t.Errorf("log does not start at a line boundary: %.20q", log)
	}
}

func TestIsGoBuildPath(t *testing.T) {
	for path, want := range map[string]bool{
		"/tmp/go-build123/b001/exe/pellicle": true,
		"/tmp/pellicle-test/pellicle":        false,
		"/home/u/go/bin/pellicle":            false,
		"/var/tmp/x/go-build9/pellicle":      true,
	} {
		if got := isGoBuildPath(path); got != want {
			t.Errorf("isGoBuildPath(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestHelpAndUnknownCommandPrintFullUsage(t *testing.T) {
	for _, a := range [][]string{{"help"}, {"-h"}, {"--help"}} {
		var out, errb bytes.Buffer
		if code := run(a, nil, &out, &errb, time.Now()); code != 0 || errb.Len() != 0 {
			t.Fatalf("%v: exit %d, stderr %q", a, code, errb.String())
		}
		for _, w := range []string{"values inject", "values list", "values set", "status render", "status lint", "hook " + strings.Join(hook.Names, "|"), "install", "doctor", "uninstall"} {
			if !strings.Contains(out.String(), w) {
				t.Errorf("%v: usage lacks %q", a, w)
			}
		}
	}
	var out, errb bytes.Buffer
	if code := run([]string{"frobnicate"}, nil, &out, &errb, time.Now()); code != 2 || errb.String() != usage {
		t.Fatalf("unknown command: exit %d, stderr %q", code, errb.String())
	}
}

func TestInjectSaysWhenFileWasChangedOutside(t *testing.T) {
	p := setup(t) // written by hand: no set_id
	if got := injectFor(t, p, "", "/x"); !strings.Contains(got, values.OutsideNote) {
		t.Fatalf("no outside-writer line: %s", got)
	}
	t.Setenv("PELLICLE_VALUES", p)
	var out, errb bytes.Buffer
	if code := run([]string{"values", "set"}, strings.NewReader(`{"add":{"name":"B","weight":2,"rule":"b."}}`), &out, &errb, time.Now()); code != 0 {
		t.Fatal(errb.String())
	}
	if got := injectFor(t, p, "", "/x"); strings.Contains(got, values.OutsideNote) {
		t.Fatalf("line present after values set: %s", got)
	}
	out.Reset()
	run([]string{"doctor", "--settings", filepath.Join(t.TempDir(), "s.json")}, nil, &out, &errb, time.Now())
	if strings.Contains(out.String(), "WARNING") {
		t.Fatalf("doctor warns on a clean file: %s", out.String())
	}
	b, _ := os.ReadFile(p)
	if err := os.WriteFile(p, []byte(strings.Replace(string(b), `"weight": 2`, `"weight": 5`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	run([]string{"doctor", "--settings", filepath.Join(t.TempDir(), "s.json")}, nil, &out, &errb, time.Now())
	if !strings.Contains(out.String(), "WARNING  "+values.OutsideNote) {
		t.Fatalf("doctor missed the outside write: %s", out.String())
	}
}

func TestValuesRestoreCommand(t *testing.T) {
	p := setup(t)
	t.Setenv("PELLICLE_VALUES", p)
	orig, _ := os.ReadFile(p)
	var out, errb bytes.Buffer
	if code := run([]string{"values", "restore"}, nil, &out, &errb, time.Now()); code != 1 {
		t.Fatal("restore without a backup exited 0")
	}
	run([]string{"values", "set"}, strings.NewReader(`{"remove":["A"]}`), &out, &errb, time.Now())
	if code := run([]string{"values", "restore"}, nil, &out, &errb, time.Now()); code != 0 {
		t.Fatal(errb.String())
	}
	if b, _ := os.ReadFile(p); string(b) != string(orig) {
		t.Fatalf("not restored: %s", b)
	}
}

// openPipe returns a pipe whose write end is never closed during the test.
func openPipe(t *testing.T) *os.File {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
	return r
}

func TestNoCommandHangsOnAPipeThatNeverCloses(t *testing.T) {
	oldH, oldU := stdin.Hook, stdin.User
	stdin.Hook, stdin.User = 150*time.Millisecond, 150*time.Millisecond
	defer func() { stdin.Hook, stdin.User = oldH, oldU }()
	p := setup(t)
	t.Setenv("PELLICLE_VALUES", p)
	t.Chdir(t.TempDir())
	if err := os.WriteFile("status-input.json", []byte(`{"context":["c"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"values", "inject"}, {"values", "set"}, {"hook", "bash-gate"}, {"hook", "content-gate"}, {"status", "render", "-"}} {
		done := make(chan int, 1)
		pipe := openPipe(t)
		go func() {
			var out, errb bytes.Buffer
			done <- run(args, pipe, &out, &errb, time.Now())
		}()
		select {
		case code := <-done:
			if args[1] == "set" && code != 2 || args[0] == "hook" && code != 0 || args[1] == "inject" && code != 0 {
				t.Errorf("%v: exit %d", args, code)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%v hung", args)
		}
	}
}

func TestInjectSkipListMatchesSessionRootDirWhenPresent(t *testing.T) {
	p := setup(t)
	in := func(cwd, root string) string {
		m := map[string]string{"cwd": cwd, "session_id": "s1"}
		if root != "" {
			m["session_root_dir"] = root
		}
		b, _ := json.Marshal(m)
		var out bytes.Buffer
		if err := inject(bytes.NewReader(b), &out, p, "/work/", time.Unix(0, 0)); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if got := in("/home/x/proj/sub", "/home/x/work/repo"); got != "" {
		t.Errorf("root on the skip list, cwd not: injected %s", got)
	}
	if got := in("/home/x/work/repo", "/home/x/proj"); got == "" {
		t.Error("cwd on the skip list, root not: nothing injected")
	}
	// No field, or one that is not an absolute path: cwd decides, as before.
	if got := in("/home/x/work/repo", ""); got != "" {
		t.Errorf("no root, cwd on the skip list: injected %s", got)
	}
	if got := in("/home/x/proj", ""); got == "" {
		t.Error("no root, cwd not on the skip list: nothing injected")
	}
	if got := in("/home/x/work/repo", "relative"); got != "" {
		t.Errorf("relative root, cwd on the skip list: injected %s", got)
	}
	log, _ := os.ReadFile(filepath.Join(filepath.Dir(p), "injected.jsonl"))
	// CLAUDE_PROJECT_DIR sits between the two.
	work := filepath.Join(t.TempDir(), "work", "repo")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_PROJECT_DIR", work)
	if got := in("/home/x/proj", ""); got != "" {
		t.Errorf("CLAUDE_PROJECT_DIR on the skip list, cwd not: injected %s", got)
	}
	if got := in("/home/x/proj", "/home/x/proj"); got == "" {
		t.Error("root did not win over CLAUDE_PROJECT_DIR")
	}
	lines := strings.Split(strings.TrimSpace(string(log)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"session_root_dir":"/home/x/proj"`) || !strings.Contains(lines[0], `"cwd":"/home/x/work/repo"`) || strings.Contains(lines[1], "session_root_dir") {
		t.Errorf("log: %s", log)
	}
}

func TestDoctorReportsTheHooksSwitch(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PELLICLE_VALUES", filepath.Join(dir, "values.json"))
	settings := filepath.Join(dir, "settings.json")
	proj := t.TempDir()
	if err := os.Mkdir(filepath.Join(proj, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(proj)
	if code := run([]string{"install", "--settings", settings}, nil, &bytes.Buffer{}, &bytes.Buffer{}, time.Now()); code != 0 {
		t.Fatalf("install %d", code)
	}
	// setKey rewrites disableAllHooks in the user settings, keeping the hooks.
	setKey := func(v string) {
		t.Helper()
		b, err := os.ReadFile(settings)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		delete(m, "disableAllHooks")
		if v != "" {
			m["disableAllHooks"] = json.RawMessage(v)
		}
		b, _ = json.Marshal(m)
		if err := os.WriteFile(settings, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	projFile := func(name, v string) {
		t.Helper()
		p := filepath.Join(proj, ".claude", name)
		if v == "" {
			_ = os.Remove(p)
			return
		}
		if err := os.WriteFile(p, []byte(`{"disableAllHooks":`+v+`}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name                 string
		user, local, project string
		code                 int
		want                 []string
	}{
		{"not set", "", "", "", 0, []string{"ok       hooks switch: disableAllHooks is not set"}},
		{"user off", "true", "", "", 1, []string{"BROKEN   hooks switch", "no pellicle hook runs in any project"}},
		{"user on", "false", "", "", 0, []string{"ok       hooks switch: disableAllHooks is false in " + settings}},
		{"project off", "", "", "true", 0, []string{"WARNING  hooks switch", "no pellicle hook runs in this project"}},
		{"user on over project off", "false", "", "true", 0, []string{"WARNING  hooks switch", "the user setting wins, so hooks run here", "before 2.1.353"}},
		{"user off over project on", "true", "", "false", 1, []string{"BROKEN   hooks switch", "it wins over", "before 2.1.353"}},
		{"local on over user off", "true", "false", "", 1, []string{"ok       hooks switch: disableAllHooks is false in", "BROKEN   hooks switch", "without its own .claude/settings.local.json"}},
		{"local off over user on", "false", "true", "", 0, []string{"WARNING  hooks switch", "settings.local.json, so no pellicle hook runs in this project"}},
	}
	for _, c := range cases {
		setKey(c.user)
		projFile("settings.local.json", c.local)
		projFile("settings.json", c.project)
		var out, errb bytes.Buffer
		code := run([]string{"doctor", "--settings", settings}, nil, &out, &errb, time.Now())
		if code != c.code {
			t.Errorf("%s: exit %d, want %d: %s", c.name, code, c.code, out.String())
		}
		for _, w := range c.want {
			if !strings.Contains(out.String(), w) {
				t.Errorf("%s: no %q in:\n%s", c.name, w, out.String())
			}
		}
		if strings.Count(out.String(), "wired") != 6 {
			t.Errorf("%s: hooks no longer reported wired:\n%s", c.name, out.String())
		}
	}
}

// With CLAUDE_CONFIG_DIR set, Claude Code does not read ~/.claude/settings.json,
// so hooks written there would never run.
func TestSettingsFollowClaudeConfigDir(t *testing.T) {
	home, conf := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PELLICLE_VALUES", filepath.Join(home, "values.json"))
	t.Chdir(t.TempDir())
	inHome := filepath.Join(home, ".claude", "settings.json")
	inConf := filepath.Join(conf, "settings.json")
	cmd := func(name string) (int, string) {
		var out, errb bytes.Buffer
		code := run([]string{name}, nil, &out, &errb, time.Now())
		return code, out.String() + errb.String()
	}

	t.Setenv("CLAUDE_CONFIG_DIR", conf)
	if code, out := cmd("install"); code != 0 || !strings.Contains(out, "Added 6 hooks to "+inConf) {
		t.Fatalf("install: %d %s", code, out)
	}
	if _, err := os.Stat(inHome); err == nil {
		t.Error("install wrote ~/.claude/settings.json with CLAUDE_CONFIG_DIR set")
	}
	if code, out := cmd("doctor"); code != 0 {
		t.Errorf("doctor: %d %s", code, out)
	}
	if code, out := cmd("uninstall"); code != 0 || !strings.Contains(out, "removed 6 from "+inConf) {
		t.Errorf("uninstall: %d %s", code, out)
	}

	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if code, out := cmd("install"); code != 0 || !strings.Contains(out, "Added 6 hooks to "+inHome) {
		t.Errorf("install without the variable: %d %s", code, out)
	}
}
