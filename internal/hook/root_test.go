package hook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const riskyInput = `{"context":["a fact"],"consequences":[{"next":"push it","leads_to":"prod changes","risky":true,"risky_command":"push --force"}]}`

// rootAndSub makes a project that has opted in and chdirs into a
// subdirectory of it that has not: where a session lands after a shell `cd`.
func rootAndSub(t *testing.T) (root, sub string) {
	t.Helper()
	root = project(t, riskyInput)
	sub = filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	return root, sub
}

// input builds a hook input the way Claude Code sends it: cwd always, and
// session_root_dir only when root is not empty.
func input(t *testing.T, cwd, root string, toolInput map[string]string) string {
	t.Helper()
	m := map[string]any{"session_id": "s1", "cwd": cwd, "tool_input": toolInput}
	if root != "" {
		m["session_root_dir"] = root
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func ls(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	return names
}

func TestSessionRootDirKeysEveryHookOnTheRoot(t *testing.T) {
	root, sub := rootAndSub(t)
	t.Setenv("STALE_MINUTES", "0")

	if got := run(t, "tool-count", input(t, sub, root, nil)); got != "" {
		t.Errorf("tool-count printed %q", got)
	}
	b, err := os.ReadFile(filepath.Join(root, countFileName))
	if err != nil || !strings.Contains(string(b), `"count":1`) {
		t.Errorf("tally not in the root: %q %v", b, err)
	}
	if got := run(t, "bash-gate", input(t, sub, root, map[string]string{"command": "git push --force"})); !strings.Contains(got, `"permissionDecision":"ask"`) {
		t.Errorf("bash-gate did not read the root's status-input.json: %q", got)
	}
	if got := run(t, "prompt", input(t, sub, root, nil)); !strings.Contains(got, "status-input.json has not been rendered yet") {
		t.Errorf("prompt did not nudge for the root: %q", got)
	}
	bad := filepath.Join(root, statusInputName)
	if err := os.WriteFile(bad, []byte(`{nope`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := run(t, "content-gate", input(t, sub, root, map[string]string{"file_path": bad})); !strings.Contains(got, "pellicle status lint") {
		t.Errorf("content-gate did not lint the root's file: %q", got)
	}
	if err := os.WriteFile(bad, []byte(riskyInput), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := run(t, "stop", input(t, sub, root, nil)); !strings.Contains(got, "systemMessage") {
		t.Errorf("stop did not render the root's report: %q", got)
	}
	if !exists(filepath.Join(root, statusFileName)) {
		t.Error("stop did not write status.txt in the root")
	}
	if got := ls(t, sub); len(got) != 0 {
		t.Errorf("files written in the subdirectory: %v", got)
	}
}

// Without the field or CLAUDE_PROJECT_DIR the working directory
// decides, as it always has: silent in a subdirectory, active in the root.
func TestNoSessionRootDirFallsBackToWorkingDirectory(t *testing.T) {
	root, sub := rootAndSub(t)
	t.Setenv("STALE_MINUTES", "0")
	for _, n := range Names {
		if got := run(t, n, input(t, sub, "", map[string]string{"command": "git push --force", "file_path": filepath.Join(root, statusInputName)})); got != "" {
			t.Errorf("%s acted from a subdirectory without session_root_dir: %q", n, got)
		}
	}
	if got := ls(t, sub); len(got) != 0 {
		t.Errorf("files written in the subdirectory: %v", got)
	}
	if exists(filepath.Join(root, countFileName)) || exists(filepath.Join(root, statusFileName)) {
		t.Error("the root was touched without session_root_dir")
	}
	t.Chdir(root)
	if got := run(t, "bash-gate", input(t, root, "", map[string]string{"command": "git push --force"})); !strings.Contains(got, `"permissionDecision":"ask"`) {
		t.Errorf("bash-gate silent in the working directory: %q", got)
	}
	run(t, "tool-count", input(t, root, "", nil))
	if !exists(filepath.Join(root, countFileName)) {
		t.Error("tool-count did not count in the working directory")
	}
}

// Claude Code 2.1.357 sends no field but sets CLAUDE_PROJECT_DIR, which a
// shell `cd` leaves alone: every hook acts on it from a subdirectory.
func TestClaudeProjectDirKeysEveryHookOnTheRoot(t *testing.T) {
	root, sub := rootAndSub(t)
	t.Setenv("CLAUDE_PROJECT_DIR", root)
	t.Setenv("STALE_MINUTES", "0")

	run(t, "tool-count", input(t, sub, "", nil))
	if b, err := os.ReadFile(filepath.Join(root, countFileName)); err != nil || !strings.Contains(string(b), `"count":1`) {
		t.Errorf("tally not in the root: %q %v", b, err)
	}
	if got := run(t, "bash-gate", input(t, sub, "", map[string]string{"command": "git push --force"})); !strings.Contains(got, `"permissionDecision":"ask"`) {
		t.Errorf("bash-gate: %q", got)
	}
	if got := run(t, "prompt", input(t, sub, "", nil)); !strings.Contains(got, "status-input.json has not been rendered yet") {
		t.Errorf("prompt: %q", got)
	}
	if got := run(t, "stop", input(t, sub, "", nil)); !strings.Contains(got, "systemMessage") {
		t.Errorf("stop: %q", got)
	}
	bad := filepath.Join(root, statusInputName)
	if err := os.WriteFile(bad, []byte(`{nope`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := run(t, "content-gate", input(t, sub, "", map[string]string{"file_path": bad})); !strings.Contains(got, "pellicle status lint") {
		t.Errorf("content-gate: %q", got)
	}
	if got := ls(t, sub); len(got) != 0 {
		t.Errorf("files written in the subdirectory: %v", got)
	}
}

// The root wins over a working directory that has opted in itself, such as a
// nested project the session has cd'd into.
func TestSessionRootDirWinsOverAnOptedInWorkingDirectory(t *testing.T) {
	root, sub := rootAndSub(t)
	if err := os.WriteFile(filepath.Join(sub, statusInputName), []byte(`{"context":["sub"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	run(t, "tool-count", input(t, sub, root, nil))
	if !exists(filepath.Join(root, countFileName)) || exists(filepath.Join(sub, countFileName)) {
		t.Errorf("counted in the wrong directory: root %v, sub %v", ls(t, root), ls(t, sub))
	}
}

func TestUnusableSessionRootDirFallsBackToWorkingDirectory(t *testing.T) {
	root := project(t, riskyInput)
	file := filepath.Join(root, "a-file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"relative": "sub",
		"gone":     filepath.Join(root, "gone"),
		"a file":   file,
	} {
		if got := run(t, "bash-gate", input(t, root, bad, map[string]string{"command": "git push --force"})); !strings.Contains(got, `"permissionDecision":"ask"`) {
			t.Errorf("%s session_root_dir: no fallback to the working directory: %q", name, got)
		}
	}
	for name, stdin := range map[string]string{
		"not a string": `{"session_root_dir":7,"tool_input":{"command":"git push --force"}}`,
		"null":         `{"session_root_dir":null,"tool_input":{"command":"git push --force"}}`,
	} {
		if got := run(t, "bash-gate", stdin); !strings.Contains(got, `"permissionDecision":"ask"`) {
			t.Errorf("%s session_root_dir: no fallback: %q", name, got)
		}
	}
	// No input at all: the hooks that need none still work.
	run(t, "tool-count", "")
	if !exists(filepath.Join(root, countFileName)) {
		t.Error("tool-count did not count with empty stdin")
	}
}

func TestProjectDir(t *testing.T) {
	cwd := project(t, "")
	other := t.TempDir()
	real, _ := filepath.EvalSymlinks(other)
	cases := []struct{ name, in, want string }{
		{"field present", `{"cwd":"` + cwd + `","session_root_dir":"` + real + `"}`, real},
		{"trailing slash cleaned", `{"session_root_dir":"` + real + `/"}`, real},
		{"field absent", `{"cwd":"/somewhere/else"}`, cwd},
		{"empty", `{"session_root_dir":""}`, cwd},
		{"no input", ``, cwd},
		{"not json", `nope`, cwd},
	}
	for _, c := range cases {
		if got := projectDir([]byte(c.in)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestProjectDirOrder(t *testing.T) {
	cwd := project(t, "")
	root, env := t.TempDir(), t.TempDir()
	file := filepath.Join(env, "a-file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	field := func(dir string) string { return `{"session_root_dir":"` + dir + `"}` }
	for _, c := range []struct{ name, in, env, want string }{
		{"field wins over env", field(root), env, root},
		{"env when no field", `{}`, env, env},
		{"env when no input", ``, env, env},
		{"env when the field is gone", field(filepath.Join(root, "gone")), env, env},
		{"env cleaned", `{}`, env + "/", env},
		{"env relative", `{}`, ".", cwd},
		{"env gone", `{}`, filepath.Join(env, "gone"), cwd},
		{"env a file", `{}`, file, cwd},
		{"env empty", `{}`, "", cwd},
	} {
		t.Setenv("CLAUDE_PROJECT_DIR", c.env)
		if got := projectDir([]byte(c.in)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
