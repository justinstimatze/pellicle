// Package hook implements the Claude Code hooks behind `pellicle hook <name>`.
// Each reads the hook's JSON on stdin and writes the hook output on stdout.
// None can fail: any internal error (or panic) ends in no output and exit 0,
// so a hook never blocks a session. Hooks only act in a project that has
// opted in by having a status-input.json in its project directory (see
// projectDir).
package hook

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/justinstimatze/pellicle/internal/lint"
	"github.com/justinstimatze/pellicle/internal/render"
	"github.com/justinstimatze/pellicle/internal/statusdata"
	hookin "github.com/justinstimatze/pellicle/internal/stdin"
	"github.com/justinstimatze/pellicle/internal/values"
)

// Names lists the hook names in documentation order.
var Names = []string{"stop", "prompt", "bash-gate", "tool-count", "content-gate"}

const (
	statusInputName = "status-input.json"
	statusFileName  = "status.txt"
	countFileName   = ".pellicle-tool-count.json"
)

// countLockWait is how long tool-count waits for the tally lock before
// skipping its increment.
var countLockWait = time.Second

// Run runs the named hook in the session's project directory (see
// projectDir) and reports whether the name is known. It never returns an error and never panics.
func Run(name string, stdin io.Reader, stdout io.Writer) (known bool) {
	var fn func(io.Reader, io.Writer, string) error
	switch name {
	case "stop":
		fn = stop
	case "prompt":
		fn = prompt
	case "bash-gate":
		fn = bashGate
	case "tool-count":
		fn = toolCount
	case "content-gate":
		fn = contentGate
	default:
		return false
	}
	defer func() { _ = recover() }()
	// Read the input once: the project directory comes from it, and the
	// gates read their tool call from the same bytes.
	var raw json.RawMessage
	_ = hookin.Decode(stdin, hookin.Hook, &raw)
	dir := projectDir(raw)
	if dir == "" {
		return true
	}
	var buf bytes.Buffer
	if fn(bytes.NewReader(raw), &buf, dir) == nil {
		_, _ = stdout.Write(buf.Bytes())
	}
	return true
}

// projectDir picks the directory a hook keeps its per-project files in.
// Claude Code versions that send `session_root_dir` in the hook input name
// the folder the session works from there; it stays put when a shell `cd`
// moves `cwd`, and follows /cd and a worktree move. It is used when it is an
// absolute path to a directory. Otherwise (an older Claude Code, no input, a
// path that is gone) CLAUDE_PROJECT_DIR is used on the same terms: Claude Code
// sets it for every hook, and a shell `cd` does not move it either. Without
// both, the hook's own working directory is used, as before the
// field existed. Empty means none could be found.
func projectDir(input []byte) string {
	var in struct {
		Root string `json:"session_root_dir"`
	}
	_ = json.Unmarshal(input, &in) // no field: Root stays empty
	for _, dir := range []string{in.Root, os.Getenv("CLAUDE_PROJECT_DIR")} {
		if IsAbsDir(dir) {
			return filepath.Clean(dir)
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	return cwd
}

// IsAbsDir reports whether path is an absolute path to an existing directory.
func IsAbsDir(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// isRepo reports whether dir is the top of a git checkout: it holds a .git
// directory, or the .git file a worktree or submodule has. Parents are not
// searched, so a repository at $HOME does not make every folder a project.
func isRepo(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// allProjects is the opt-in switch: with PELLICLE_ALL_PROJECTS=1 the prompt
// hook asks for a status-input.json in any git checkout (see isRepo), except
// those whose path contains an entry of PELLICLE_VALUES_SKIP. The other hooks stay silent
// until the file exists.
func allProjects() bool { return os.Getenv("PELLICLE_ALL_PROJECTS") == "1" }

// skipped reports whether cwd is on the PELLICLE_VALUES_SKIP list. The list
// only covers the status hooks while the all-projects switch is on.
func skipped(cwd string) bool {
	if !allProjects() {
		return false
	}
	for _, s := range strings.Split(os.Getenv("PELLICLE_VALUES_SKIP"), ":") {
		if s != "" && strings.Contains(cwd, s) {
			return true
		}
	}
	return false
}

// active reports whether the status hooks act in cwd: it has a
// status-input.json and is not skipped.
func active(cwd string) bool {
	return !skipped(cwd) && exists(filepath.Join(cwd, statusInputName))
}

func exists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

// emit writes v as one compact JSON line, without HTML escaping.
func emit(out io.Writer, v any) error {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return err
	}
	_, err := out.Write(b.Bytes())
	return err
}

func hookOutput(event, key, text string) map[string]any {
	return map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": event, key: text}}
}

// stop is the Stop hook: it re-renders status.txt from status-input.json
// (falling back to git facts when that file holds nothing renderable) and
// emits its text as the hook's systemMessage, once per turn. Re-rendering
// always, not only when status.txt is stale, recovers content written to
// status-input.json on a turn that never rendered it.
func stop(_ io.Reader, out io.Writer, cwd string) error {
	input := filepath.Join(cwd, statusInputName)
	status := filepath.Join(cwd, statusFileName)
	if !active(cwd) {
		return nil
	}
	reason := ""
	if hasRealContent(input) || !parses(input) {
		var stderr bytes.Buffer
		if render.Main([]string{"-dir", cwd, "-out", status, input}, nil, io.Discard, &stderr) == 0 {
			return emitStatus(out, status, "")
		}
		reason = strings.TrimPrefix(strings.TrimSpace(stderr.String()), "pellicle status render: ")
		if reason != "" {
			reason = statusInputName + " not rendered: " + reason
		}
	}
	// Nothing real to show, or render rejected it: synthetic git facts.
	b, err := json.Marshal(gitSummary(cwd, time.Now()))
	if err != nil {
		return err
	}
	render.Main([]string{"-dir", cwd, "-out", status, "-"}, bytes.NewReader(b), io.Discard, io.Discard)
	return emitStatus(out, status, reason)
}

// emitStatus emits status.txt as the systemMessage, with a reason line under
// it when status-input.json was not rendered.
func emitStatus(out io.Writer, status, reason string) error {
	b, err := os.ReadFile(status)
	if err != nil {
		return nil
	}
	msg := string(b)
	if reason != "" {
		msg = strings.TrimRight(msg, "\n") + "\n\n" + reason + "\n"
	}
	return emit(out, map[string]string{"systemMessage": msg})
}

// parses reports whether path holds JSON that decodes as status data.
func parses(path string) bool {
	_, err := lint.Load(path)
	return err == nil
}

// hasRealContent: status-input.json has at least one Context, Contribution
// or Consequence entry. Whether this turn wrote it is irrelevant.
func hasRealContent(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var d struct {
		Context       []json.RawMessage `json:"context"`
		Contributions []json.RawMessage `json:"contributions"`
		Consequences  []json.RawMessage `json:"consequences"`
	}
	if json.Unmarshal(b, &d) != nil {
		return false
	}
	return len(d.Context)+len(d.Contributions)+len(d.Consequences) > 0
}

// gitTimeout bounds all git calls of one Stop hook run, so a hung git (a
// stalled network mount, a lock) cannot hold up the end of a turn.
var gitTimeout = 2 * time.Second

// gitSummary builds status data from facts that are always available:
// branch, uncommitted count, and the last commit's subject and age. When git
// does not answer within gitTimeout, the git facts are left out.
func gitSummary(cwd string, now time.Time) statusdata.StatusData {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	git := func(args ...string) (string, bool) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.fsmonitor=false", "-C", cwd}, args...)...)
		// A git child that outlives the kill must not keep the pipe open.
		cmd.WaitDelay = 200 * time.Millisecond
		b, err := cmd.Output()
		return strings.TrimSpace(string(b)), err == nil
	}
	branch, ok := git("rev-parse", "--abbrev-ref", "HEAD")
	if ctx.Err() != nil {
		return statusdata.StatusData{Context: []string{fmt.Sprintf("git did not answer, %s", now.Format("15:04:05"))}}
	}
	if !ok || branch == "" {
		branch = "no-git"
	}
	changed := 0
	porcelain, _ := git("status", "--porcelain")
	for _, l := range strings.Split(porcelain, "\n") {
		if l != "" && !ownFile(l) {
			changed++
		}
	}
	line := fmt.Sprintf("%s, %d uncommitted, %s", branch, changed, now.Format("15:04:05"))
	subject, _ := git("log", "-1", "--format=%s")
	age, _ := git("log", "-1", "--format=%cr")
	if ctx.Err() != nil {
		return statusdata.StatusData{Context: []string{fmt.Sprintf("git did not answer, %s", now.Format("15:04:05"))}}
	}
	ctxLines := []string{line}
	if subject != "" {
		ctxLines = append(ctxLines, fmt.Sprintf("last commit: %s (%s)", subject, age))
	}
	return statusdata.StatusData{Context: ctxLines}
}

// ownFile reports whether a `git status --porcelain` line is one of
// pellicle's own files, which are not the project's uncommitted work.
func ownFile(line string) bool {
	if len(line) < 4 {
		return false
	}
	path := line[3:]
	if i := strings.LastIndex(path, " -> "); i >= 0 {
		path = path[i+4:]
	}
	path = strings.Trim(path, `"`)
	base := filepath.Base(path)
	for _, own := range []string{statusInputName, statusFileName, countFileName} {
		if base == own || strings.HasPrefix(base, own+".") {
			return true
		}
	}
	return false
}

// prompt is the UserPromptSubmit hook: it nudges Claude to update
// status-input.json when that is older than STALE_MINUTES (default 7), or
// when no report has been rendered yet. The age is the input's, not
// status.txt's: the Stop hook rewrites status.txt every turn, so its age only
// says when the last turn ended.
func prompt(_ io.Reader, out io.Writer, cwd string) error {
	if skipped(cwd) {
		return nil
	}
	input := filepath.Join(cwd, statusInputName)
	if !exists(input) {
		if !allProjects() || !isRepo(cwd) {
			return nil
		}
		msg := "pellicle: this project has no " + statusInputName + ". Create it with real content (a settled fact, a decision, the next step) so the report can show it. " + SchemaReminder
		return emit(out, hookOutput("UserPromptSubmit", "additionalContext", msg))
	}
	stale := 7
	if n, err := strconv.Atoi(os.Getenv("STALE_MINUTES")); err == nil && n >= 0 {
		stale = n
	}
	msg := "pellicle: status-input.json has not been rendered yet."
	if exists(filepath.Join(cwd, statusFileName)) {
		fi, err := os.Stat(input)
		if err != nil {
			return nil
		}
		if time.Since(fi.ModTime()) < time.Duration(stale)*time.Minute {
			return nil
		}
		msg = fmt.Sprintf("pellicle: status-input.json hasn't been updated in %d+ min.", stale)
	}
	msg += " If this turn does anything worth reflecting (a decision, a fix, a milestone), update status-input.json with real content before finishing; the Stop hook renders it. " + SchemaReminder
	return emit(out, hookOutput("UserPromptSubmit", "additionalContext", msg))
}

// SchemaReminder is the one-line schema Claude is shown where it writes
// status-input.json.
const SchemaReminder = `Schema: {"context":[str],"contributions":[{"decision":str,"pushing":[str],"constraining":[str],"durability":"provisional"|"durable"}],"consequences":[{"next":str,"leads_to":str}]}; pushing and constraining each need a factor, and when a standing value decided it, make the first factor "<value name>: took X over Y".`

// bashGate is the PreToolUse (Bash) hook that makes a Consequence's `risky`
// flag operational: when the newest Consequence is risky and names a
// risky_command, a Bash call containing that literal text (a fixed-string
// substring match, never a regex) escalates to an "ask" prompt. Only ever
// "ask", never "deny": it is Claude's own self-assessment surfacing to the
// human, not a unilateral block. It must run synchronously (no "async") or
// its decision arrives after the call has already run. It does nothing
// whenever anything is uncertain.
func bashGate(in io.Reader, out io.Writer, cwd string) error {
	input := filepath.Join(cwd, statusInputName)
	if !active(cwd) {
		return nil
	}
	var call struct {
		ToolInput struct {
			Command string `json:"command"`
		} `json:"tool_input"`
	}
	if hookin.Decode(in, hookin.Hook, &call) != nil || call.ToolInput.Command == "" {
		return nil
	}
	b, err := os.ReadFile(input)
	if err != nil {
		return nil
	}
	// The full consequences array, not render's capped view.
	var d struct {
		Consequences []json.RawMessage `json:"consequences"`
	}
	if json.Unmarshal(b, &d) != nil || len(d.Consequences) == 0 {
		return nil
	}
	var last struct {
		Risky        any `json:"risky"`
		RiskyCommand any `json:"risky_command"`
		Next         any `json:"next"`
		LeadsTo      any `json:"leads_to"`
	}
	if json.Unmarshal(d.Consequences[len(d.Consequences)-1], &last) != nil {
		return nil
	}
	if text(last.Risky) != "true" {
		return nil
	}
	pattern := text(last.RiskyCommand)
	if pattern == "" || !strings.Contains(call.ToolInput.Command, pattern) {
		return nil
	}
	reason := fmt.Sprintf("pellicle flagged this: %s -- %s", text(last.Next), text(last.LeadsTo))
	return emit(out, map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName":            "PreToolUse",
		"permissionDecision":       "ask",
		"permissionDecisionReason": reason,
	}})
}

// text renders a decoded JSON value as a string: strings as they are, null
// and false as empty, anything else as its JSON text.
func text(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		if !t {
			return ""
		}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// toolCount is the PostToolUse hook with an empty matcher: it fires on every
// tool call in every project, so it is the hot path. It increments `count`
// in .pellicle-tool-count.json, the raw material behind render's "N calls,
// Xm" tally; render alone decides when a goal is new and resets the counter.
// It reads stdin only (in Run) to find the project directory. A malformed count file is left untouched (render
// repairs it on the next render of a new goal). The read-modify-write runs
// under a flock on .pellicle-tool-count.json.lock; when the lock is not
// free within countLockWait the increment is skipped rather than blocking
// the tool call. The write is a temp file plus rename.
func toolCount(_ io.Reader, _ io.Writer, cwd string) error {
	if !active(cwd) {
		return nil
	}
	unlock, err := values.Lock(filepath.Join(cwd, countFileName+".lock"), countLockWait)
	if err != nil {
		return nil
	}
	defer unlock()
	countFile := filepath.Join(cwd, countFileName)
	now := float64(time.Now().Unix())
	cur := struct {
		Goal  string  `json:"goal"`
		Count float64 `json:"count"`
		Since float64 `json:"since"`
	}{Since: now}
	if b, err := os.ReadFile(countFile); err == nil {
		var in struct {
			Goal  *string  `json:"goal"`
			Count *float64 `json:"count"`
			Since *float64 `json:"since"`
		}
		if json.Unmarshal(b, &in) != nil {
			return nil
		}
		if in.Goal != nil {
			cur.Goal = *in.Goal
		}
		if in.Count != nil {
			cur.Count = *in.Count
		}
		if in.Since != nil {
			cur.Since = *in.Since
		}
	}
	cur.Count++
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(cur); err != nil {
		return nil
	}
	tmp, err := os.CreateTemp(cwd, countFileName+".*")
	if err != nil {
		return nil
	}
	_, werr := tmp.Write(b.Bytes())
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), countFile)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
	}
	return nil
}

// contentGate is the PostToolUse (Edit|Write) hook: right after Claude edits
// this project's status-input.json it runs the validator and hands back,
// as additionalContext, the errors (render will refuse the file) and the
// warnings (over-budget fields, citations that do not match a value). Never
// a permissionDecision: it is a nudge. The edited path is checked before
// anything else is read, so an edit anywhere else costs one string
// comparison.
func contentGate(in io.Reader, out io.Writer, cwd string) error {
	input := filepath.Join(cwd, statusInputName)
	if !active(cwd) {
		return nil
	}
	var call struct {
		ToolInput struct {
			FilePath string `json:"file_path"`
		} `json:"tool_input"`
	}
	if hookin.Decode(in, hookin.Hook, &call) != nil || call.ToolInput.FilePath != input {
		return nil
	}
	d, err := lint.Load(input)
	if err != nil {
		return emit(out, hookOutput("PostToolUse", "additionalContext", "pellicle status lint: "+err.Error()+"; render will refuse it until it is valid JSON. "+SchemaReminder))
	}
	errs, warns := lint.Validate(d, values.Path())
	var msgs []string
	if len(errs) > 0 {
		lines := make([]string, len(errs))
		for i, e := range errs {
			lines[i] = e.Line
		}
		msgs = append(msgs, "pellicle status lint: render will refuse status-input.json until this is fixed: "+strings.Join(lines, "; "))
	}
	var over []lint.Issue
	var cited []string
	for _, w := range warns {
		if w.Kind == lint.KindBudget {
			over = append(over, w)
		} else {
			cited = append(cited, w.Line)
		}
	}
	if len(cited) > 0 {
		msgs = append(msgs, "pellicle status lint: "+strings.Join(cited, "; "))
	}
	if len(over) > 0 {
		// Field labels only: the offending text is already in the file Claude
		// just wrote. The newest five, not the oldest: arrays are append-only by
		// convention, so a backlog of old violations sits at the front and the
		// fields just written at the end.
		shown := over
		if len(shown) > 5 {
			shown = shown[len(shown)-5:]
		}
		labels := make([]string, len(shown))
		for i, o := range shown {
			labels[i] = o.Label
		}
		list := strings.Join(labels, ", ")
		if len(over) > 5 {
			list += fmt.Sprintf(" (+%d older)", len(over)-5)
		}
		msgs = append(msgs, fmt.Sprintf("pellicle status lint: %d field(s) over render's own length budget in status-input.json (%s) -- render will silently truncate these with … at maxLineWords=%d. Tighten them now if they're still load-bearing, or leave them if the truncation is fine.", len(over), list, statusdata.MaxFieldWords))
	}
	if len(msgs) == 0 {
		return nil
	}
	return emit(out, hookOutput("PostToolUse", "additionalContext", strings.Join(msgs, "\n")))
}
