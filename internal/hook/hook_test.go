package hook

import (
	"encoding/json"
	"github.com/justinstimatze/pellicle/internal/stdin"
	"github.com/justinstimatze/pellicle/internal/values"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// project makes a temp working directory, optionally holding a
// status-input.json, and chdirs into it.
func project(t *testing.T, input string) string {
	t.Helper()
	dir := t.TempDir()
	if input != "" {
		if err := os.WriteFile(filepath.Join(dir, statusInputName), []byte(input), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	real, _ := filepath.EvalSymlinks(dir)
	t.Chdir(real)
	return real
}

func run(t *testing.T, name, stdin string) string {
	t.Helper()
	var out strings.Builder
	if !Run(name, strings.NewReader(stdin), &out) {
		t.Fatalf("unknown hook %q", name)
	}
	return out.String()
}

func TestUnknownHook(t *testing.T) {
	if Run("nope", strings.NewReader(""), &strings.Builder{}) {
		t.Fatal("unknown name reported known")
	}
}

func TestNoOptInIsSilentForEveryHook(t *testing.T) {
	project(t, "")
	for _, n := range Names {
		if got := run(t, n, `{"tool_input":{"command":"x","file_path":"y"}}`); got != "" {
			t.Errorf("%s printed %q without a status-input.json", n, got)
		}
	}
	if _, err := os.Stat(statusFileName); err == nil {
		t.Error("stop created status.txt")
	}
	if _, err := os.Stat(countFileName); err == nil {
		t.Error("tool-count created a count file")
	}
}

func TestBashGate(t *testing.T) {
	risky := `{"consequences":[{"next":"old","leads_to":"x","risky":true,"risky_command":"rm"},{"next":"push it","leads_to":"prod changes","risky":true,"risky_command":"push --force"}]}`
	cases := []struct {
		name, input, stdin string
		ask                bool
	}{
		{"match", risky, `{"tool_input":{"command":"git push --force origin"}}`, true},
		{"older risky entry ignored", risky, `{"tool_input":{"command":"rm -rf x"}}`, false},
		{"no match", risky, `{"tool_input":{"command":"git status"}}`, false},
		{"literal not regex", strings.Replace(risky, "push --force", "a.c", 1), `{"tool_input":{"command":"abc"}}`, false},
		{"not risky", strings.Replace(risky, `"risky":true,"risky_command":"push`, `"risky":false,"risky_command":"push`, 1), `{"tool_input":{"command":"git push --force"}}`, false},
		{"risky as string true", `{"consequences":[{"next":"n","leads_to":"l","risky":"true","risky_command":"zz"}]}`, `{"tool_input":{"command":"zz"}}`, true},
		{"no command", risky, `{"tool_input":{}}`, false},
		{"empty pattern", `{"consequences":[{"risky":true,"risky_command":""}]}`, `{"tool_input":{"command":"x"}}`, false},
		{"no consequences", `{"context":["a"]}`, `{"tool_input":{"command":"x"}}`, false},
		{"bad input json", `{nope`, `{"tool_input":{"command":"x"}}`, false},
		{"bad stdin", risky, `not json`, false},
		{"empty stdin", risky, ``, false},
	}
	for _, c := range cases {
		project(t, c.input)
		got := run(t, "bash-gate", c.stdin)
		if !c.ask {
			if got != "" {
				t.Errorf("%s: printed %q", c.name, got)
			}
			continue
		}
		var m map[string]map[string]string
		if err := json.Unmarshal([]byte(got), &m); err != nil {
			t.Errorf("%s: output %q: %v", c.name, got, err)
			continue
		}
		h := m["hookSpecificOutput"]
		if h["hookEventName"] != "PreToolUse" || h["permissionDecision"] != "ask" || !strings.HasPrefix(h["permissionDecisionReason"], "pellicle flagged this: ") {
			t.Errorf("%s: %v", c.name, h)
		}
	}
	project(t, risky)
	if got := run(t, "bash-gate", `{"tool_input":{"command":"git push --force"}}`); !strings.Contains(got, "pellicle flagged this: push it -- prod changes") {
		t.Errorf("reason text: %q", got)
	}
}

func TestToolCount(t *testing.T) {
	cases := []struct {
		name, before string
		count        float64 // expected after; 0 = file unchanged
		goal         string
	}{
		{"missing file", "", 1, ""},
		{"increments", `{"goal":"g","count":4,"since":100}`, 5, "g"},
		{"defaults missing fields", `{}`, 1, ""},
		{"null goal", `{"goal":null,"count":2}`, 3, ""},
		{"malformed left alone", `{nope`, 0, ""},
		{"non-numeric count left alone", `{"goal":"g","count":"x","since":1}`, 0, ""},
	}
	for _, c := range cases {
		dir := project(t, `{}`)
		cf := filepath.Join(dir, countFileName)
		if c.before != "" {
			if err := os.WriteFile(cf, []byte(c.before), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := run(t, "tool-count", ""); got != "" {
			t.Errorf("%s: printed %q", c.name, got)
		}
		b, _ := os.ReadFile(cf)
		if c.count == 0 {
			if string(b) != c.before {
				t.Errorf("%s: file changed to %q", c.name, b)
			}
			continue
		}
		var v struct {
			Goal  string
			Count float64
			Since float64
		}
		if err := json.Unmarshal(b, &v); err != nil || v.Count != c.count || v.Goal != c.goal || v.Since == 0 {
			t.Errorf("%s: %q (%v)", c.name, b, err)
		}
		if strings.Contains(string(b), "2e") || strings.Contains(string(b), ".") {
			t.Errorf("%s: numbers not plain integers: %q", c.name, b)
		}
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), countFileName+".") && e.Name() != countFileName+".lock" {
				t.Errorf("%s: temp file left: %s", c.name, e.Name())
			}
		}
	}
	dir := project(t, `{}`)
	if err := os.WriteFile(filepath.Join(dir, countFileName), []byte(`{"goal":"g","count":1,"since":7}`), 0o600); err != nil {
		t.Fatal(err)
	}
	run(t, "tool-count", "")
	if b, _ := os.ReadFile(filepath.Join(dir, countFileName)); string(b) != `{"goal":"g","count":2,"since":7}`+"\n" {
		t.Errorf("key order/format: %q", b)
	}
}

func TestPrompt(t *testing.T) {
	old := time.Now().Add(-8 * time.Minute)
	cases := []struct {
		name     string
		input    bool
		inputAge *time.Time // nil: no status.txt either
		env      string
		nudge    bool
		mins     string
	}{
		{"no opt-in", false, nil, "", false, ""},
		{"no status.txt", true, nil, "", true, ""},
		{"fresh", true, ptr(time.Now()), "", false, ""},
		{"stale", true, &old, "", true, "7+"},
		{"custom threshold", true, &old, "10", false, ""},
		{"custom threshold stale", true, &old, "3", true, "3+"},
		{"bad env falls back", true, &old, "abc", true, "7+"},
	}
	for _, c := range cases {
		in := ""
		if c.input {
			in = `{}`
		}
		dir := project(t, in)
		if c.inputAge != nil {
			// status.txt is always fresh: the Stop hook rewrites it every turn.
			if err := os.WriteFile(filepath.Join(dir, statusFileName), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(filepath.Join(dir, statusInputName), *c.inputAge, *c.inputAge); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("STALE_MINUTES", c.env)
		got := run(t, "prompt", "")
		if !c.nudge {
			if got != "" {
				t.Errorf("%s: printed %q", c.name, got)
			}
			continue
		}
		var m map[string]map[string]string
		if err := json.Unmarshal([]byte(got), &m); err != nil {
			t.Fatalf("%s: %q: %v", c.name, got, err)
		}
		h := m["hookSpecificOutput"]
		lead := "has not been rendered yet"
		if c.mins != "" {
			lead = "updated in " + c.mins + " min"
		}
		if h["hookEventName"] != "UserPromptSubmit" || !strings.Contains(h["additionalContext"], lead) || !strings.Contains(h["additionalContext"], "update status-input.json") || !strings.Contains(h["additionalContext"], `"<value name>: took X over Y"`) {
			t.Errorf("%s: %v", c.name, h)
		}
	}
}

// A turn that ends without touching status-input.json must not count as a
// refresh, or a session with quick turns is never reminded.
func TestStopDoesNotSilenceThePromptReminder(t *testing.T) {
	dir := project(t, `{"context":["old fact"]}`)
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, statusInputName), old, old); err != nil {
		t.Fatal(err)
	}
	if got := run(t, "stop", `{}`); !strings.Contains(got, "old fact") {
		t.Fatalf("stop printed %q", got)
	}
	if got := run(t, "prompt", `{}`); !strings.Contains(got, "status-input.json hasn't been updated in 7+ min") {
		t.Errorf("prompt after stop printed %q", got)
	}
}

func ptr[T any](v T) *T { return &v }

func TestContentGate(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("w ", 25))
	var ctx []string
	for i := 0; i < 7; i++ {
		ctx = append(ctx, `"`+long+`"`)
	}
	over7 := `{"context":[` + strings.Join(ctx, ",") + `]}`
	over1 := `{"context":["` + long + `"]}`
	clean := `{"context":["short"]}`
	cases := []struct {
		name, input, path string // path "" = the project's status-input.json
		want              []string
	}{
		{"clean", clean, "", nil},
		{"other file", over1, "/elsewhere/status-input.json", nil},
		{"one over", over1, "", []string{"1 field(s) over", "(context[0])", "maxLineWords=20", "PostToolUse"}},
		{"newest five, older tail", over7, "", []string{"7 field(s) over", "(context[2], context[3], context[4], context[5], context[6] (+2 older))"}},
		{"unparseable", `{nope`, "", []string{"render will refuse it until it is valid JSON", "Schema:"}},
		{"empty constraining", `{"contributions":[{"decision":"d","pushing":["p"],"constraining":[],"durability":"durable"}]}`, "", []string{"render will refuse status-input.json until this is fixed: contributions[0].constraining is empty"}},
	}
	for _, c := range cases {
		dir := project(t, c.input)
		p := c.path
		if p == "" {
			p = filepath.Join(dir, statusInputName)
		}
		got := run(t, "content-gate", `{"tool_input":{"file_path":`+quote(p)+`}}`)
		if c.want == nil {
			if got != "" {
				t.Errorf("%s: printed %q", c.name, got)
			}
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: missing %q in %q", c.name, w, got)
			}
		}
		if strings.Count(got, "\n") != 1 {
			t.Errorf("%s: not exactly one line: %q", c.name, got)
		}
	}
	project(t, over1)
	for _, in := range []string{``, `nope`, `{}`} {
		if got := run(t, "content-gate", in); got != "" {
			t.Errorf("stdin %q printed %q", in, got)
		}
	}
}

func quote(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestStop(t *testing.T) {
	good := `{"context":["a real fact"],"contributions":[],"consequences":[]}`
	cases := []struct {
		name, input string
		want        []string
	}{
		{"no opt-in", "", nil},
		{"renders real content", good, []string{"a real fact"}},
		{"empty falls back to git facts", `{}`, []string{"no-git, 0 uncommitted, "}},
		{"invalid contribution falls back", `{"context":["c"],"contributions":[{"decision":"d","pushing":["p"],"constraining":[],"durability":"durable"}]}`, []string{"uncommitted", "status-input.json not rendered: contributions[0].constraining is empty"}},
		{"unparseable falls back", `{nope`, []string{"uncommitted", "status-input.json not rendered: parse JSON: "}},
	}
	for _, c := range cases {
		dir := project(t, c.input)
		t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
		got := run(t, "stop", `{}`)
		if c.want == nil {
			if got != "" {
				t.Errorf("%s: printed %q", c.name, got)
			}
			continue
		}
		var m map[string]string
		if err := json.Unmarshal([]byte(got), &m); err != nil || len(m) != 1 || strings.Count(got, "\n") != 1 {
			t.Fatalf("%s: want one object on one line, got %q (%v)", c.name, got, err)
		}
		st, _ := os.ReadFile(filepath.Join(dir, statusFileName))
		if !strings.HasPrefix(m["systemMessage"], strings.TrimRight(string(st), "\n")) || (len(c.want) == 1 && m["systemMessage"] != string(st)) {
			t.Errorf("%s: systemMessage differs from status.txt", c.name)
		}
		for _, w := range c.want {
			if !strings.Contains(m["systemMessage"], w) {
				t.Errorf("%s: missing %q in %q", c.name, w, m["systemMessage"])
			}
		}
	}
}

func TestStopFallbackInGitRepoShowsLastCommit(t *testing.T) {
	dir := project(t, `{}`)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // a global ignore file would hide status-input.json
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "first thing"}} {
		cmd := execGit(dir, args...)
		if err := cmd.Run(); err != nil {
			t.Skip("git unavailable:", err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "work.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := run(t, "stop", `{}`)
	for _, w := range []string{"main, 1 uncommitted", "last commit: first thing (", "ago)"} {
		// work.txt counts; pellicle's own status-input.json and status.txt do not.
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in %q", w, got)
		}
	}
}

func TestStopPrunesInputAndDoesNotPrintOnRenderFailureWithoutStatus(t *testing.T) {
	dir := project(t, `{"context":["1","2","3","4","5","6","7","8"]}`)
	run(t, "stop", `{}`)
	b, _ := os.ReadFile(filepath.Join(dir, statusInputName))
	if strings.Contains(string(b), `"1"`) {
		t.Errorf("input not pruned to the newest entries: %s", b)
	}
}

func TestStopKeepsUnknownFieldsAndExpiredConsequence(t *testing.T) {
	in := `{"my_notes":"keep","context":["a"],"contributions":[],"consequences":[{"next":"old goal","leads_to":"x","owner":"me"}]}`
	dir := project(t, in)
	tc := `{"goal":"old goal","count":99,"since":1}`
	if err := os.WriteFile(filepath.Join(dir, countFileName), []byte(tc), 0o600); err != nil {
		t.Fatal(err)
	}
	got := run(t, "stop", `{}`)
	if strings.Contains(got, "old goal") {
		t.Errorf("expired consequence shown: %q", got)
	}
	b, _ := os.ReadFile(filepath.Join(dir, statusInputName))
	if string(b) != in {
		t.Errorf("input rewritten: %s", b)
	}
}

func TestStopGitTimeoutRendersWithoutGitFacts(t *testing.T) {
	project(t, `{}`)
	bin := t.TempDir()
	// A git that hangs, with a child that keeps the output pipe open.
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	old := gitTimeout
	gitTimeout = 300 * time.Millisecond
	defer func() { gitTimeout = old }()
	start := time.Now()
	got := run(t, "stop", `{}`)
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("stop took %v with a hung git", d)
	}
	if !strings.Contains(got, "systemMessage") || strings.Contains(got, "uncommitted") {
		t.Errorf("want a report without git facts, got %q", got)
	}
}

func execGit(dir string, args ...string) *exec.Cmd {
	c := exec.Command("git", args...)
	c.Dir = dir
	return c
}

func TestToolCountParallelHooksLoseNoIncrement(t *testing.T) {
	dir := project(t, `{"context":["x"]}`)
	const n = 40
	// A loaded host can hold the lock past the production wait; this test is
	// about lost increments, not the timeout.
	old := countLockWait
	countLockWait = time.Minute
	defer func() { countLockWait = old }()
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := toolCount(nil, nil, dir); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	b, err := os.ReadFile(filepath.Join(dir, countFileName))
	if err != nil {
		t.Fatal(err)
	}
	var v struct{ Count int }
	if err := json.Unmarshal(b, &v); err != nil || v.Count != n {
		t.Fatalf("count %d (%v) in %s, want %d", v.Count, err, b, n)
	}
}

func TestToolCountSkipsWhenLockStaysHeld(t *testing.T) {
	dir := project(t, `{"context":["x"]}`)
	unlock, err := values.Lock(filepath.Join(dir, countFileName+".lock"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	start := time.Now()
	if err := toolCount(nil, nil, dir); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 3*time.Second {
		t.Error("hook blocked past its lock wait")
	}
	if _, err := os.Stat(filepath.Join(dir, countFileName)); err == nil {
		t.Error("increment written while the lock was held")
	}
}

func gitDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestAllProjectsSwitch(t *testing.T) {
	prompt := func() string { return run(t, "prompt", "") }
	// Off: a project without status-input.json stays silent.
	project(t, "")
	if got := prompt(); got != "" {
		t.Fatalf("switch off printed %q", got)
	}
	// On, but not a git checkout (a folder of projects): still silent, also
	// when a parent is one.
	t.Setenv("PELLICLE_ALL_PROJECTS", "1")
	if got := prompt(); got != "" {
		t.Errorf("not a checkout, printed %q", got)
	}
	parent := project(t, "")
	gitDir(t, parent)
	nested := filepath.Join(parent, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(nested)
	if got := prompt(); got != "" {
		t.Errorf("below a checkout, printed %q", got)
	}
	// A worktree has a .git file, not a directory.
	if err := os.WriteFile(filepath.Join(nested, ".git"), []byte("gitdir: x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := prompt(); got == "" {
		t.Error("worktree: silent")
	}
	// In a checkout it asks Claude to create the file, with the schema.
	gitDir(t, project(t, ""))
	got := prompt()
	for _, w := range []string{"no status-input.json", "Create it with real content", `<value name>: took X over Y`} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in %q", w, got)
		}
	}
	// The other hooks stay silent until the file exists.
	for _, n := range []string{"stop", "bash-gate", "tool-count", "content-gate"} {
		if out := run(t, n, `{"tool_input":{"command":"x","file_path":"y"}}`); out != "" {
			t.Errorf("%s printed %q without a file", n, out)
		}
	}
	if _, err := os.Stat(countFileName); err == nil {
		t.Error("tool-count wrote a count file")
	}
	// A skipped directory is silent even with the switch on.
	dir := project(t, "")
	gitDir(t, dir)
	t.Setenv("PELLICLE_VALUES_SKIP", "nothing:"+filepath.Base(dir))
	if got := prompt(); got != "" {
		t.Errorf("skipped dir printed %q", got)
	}
	// The skip list also silences the other hooks where the file exists.
	dir = project(t, `{"context":["fact"]}`)
	t.Setenv("PELLICLE_VALUES_SKIP", filepath.Base(dir))
	if got := run(t, "stop", `{}`); got != "" {
		t.Errorf("skipped dir stop printed %q", got)
	}
	// Switch off: the skip list does not cover the status hooks.
	t.Setenv("PELLICLE_ALL_PROJECTS", "")
	if got := run(t, "stop", `{}`); !strings.Contains(got, "fact") {
		t.Errorf("switch off, stop printed %q", got)
	}
}

func TestStdinHooksGiveUpOnAPipeThatNeverCloses(t *testing.T) {
	project(t, `{"context":["x"]}`)
	old := stdin.Hook
	stdin.Hook = 100 * time.Millisecond
	defer func() { stdin.Hook = old }()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	for _, name := range []string{"bash-gate", "content-gate"} {
		done := make(chan string, 1)
		go func() {
			var out strings.Builder
			Run(name, r, &out)
			done <- out.String()
		}()
		select {
		case got := <-done:
			if got != "" {
				t.Errorf("%s printed %q", name, got)
			}
		case <-time.After(3 * time.Second):
			t.Errorf("%s hung", name)
		}
	}
}

func TestGitSummaryIgnoresOwnFilesAndDisablesFsmonitor(t *testing.T) {
	dir := project(t, `{}`)
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "first"}} {
		if err := execGit(dir, args...).Run(); err != nil {
			t.Skip("git unavailable:", err)
		}
	}
	for _, f := range []string{statusFileName, countFileName, countFileName + ".lock", countFileName + ".123", statusInputName + ".tmp9", statusFileName + ".tmp9"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	line := func() string { return gitSummary(dir, time.Unix(0, 0)).Context[0] }
	if got := line(); !strings.HasPrefix(got, "main, 0 uncommitted") {
		t.Errorf("own files counted: %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "real.go"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := line(); !strings.HasPrefix(got, "main, 1 uncommitted") {
		t.Errorf("project file not counted: %q", got)
	}
	// Every git call runs with the file-system monitor off.
	bin := t.TempDir()
	log := filepath.Join(bin, "args")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	line()
	b, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) < 3 {
		t.Fatalf("git calls: %q", b)
	}
	for _, l := range lines {
		if !strings.HasPrefix(l, "-c core.fsmonitor=false ") {
			t.Errorf("git called without fsmonitor off: %q", l)
		}
	}
}
