// pellicle manages a person's standing values: tradeoffs learned from
// their corrections, given to Claude Code at session start.
//
//	pellicle values inject   SessionStart hook: reads the hook's JSON on stdin,
//	                         prints the values as additionalContext
//	pellicle values list     prints the values; --json for other tools
//	pellicle values set      applies a JSON change from stdin under a lock
//	pellicle values restore  puts values.json.bak back as the values file
//	pellicle status render   renders status.txt from status-input.json
//	pellicle status lint     checks status-input.json field lengths
//	pellicle hook NAME       a Claude Code hook: stop, prompt, bash-gate,
//	                         tool-count or content-gate
//	pellicle install         wires every hook into Claude Code settings
//	pellicle doctor          checks the wiring; uninstall removes it
//
// The values file is $PELLICLE_VALUES, else $XDG_DATA_HOME/pellicle/values.json.
// Injection is skipped while a file named "off" sits beside it, and for any
// working directory containing one of the colon-separated substrings in
// $PELLICLE_VALUES_SKIP. Each injection appends a line to injected.jsonl
// beside the values file (time, session id and working directory; the file is
// kept under about 1 MB by dropping its oldest half).
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/justinstimatze/pellicle/internal/hook"
	"github.com/justinstimatze/pellicle/internal/install"
	"github.com/justinstimatze/pellicle/internal/lint"
	"github.com/justinstimatze/pellicle/internal/render"
	in "github.com/justinstimatze/pellicle/internal/stdin"
	"github.com/justinstimatze/pellicle/internal/values"
)

// version is "dev" by default and baked at release time via -ldflags; the
// git tag is the single source of truth.
var version = "dev"

func buildVersion() string {
	if version != "dev" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return version
}

// usage lists every command. The hook names come from hook.Names.
var usage = `usage: pellicle values inject         SessionStart hook: inject the values list
       pellicle values list [--json]  print the values
       pellicle values set            apply a JSON change from stdin
       pellicle values restore        put values.json.bak back as the values file
       pellicle status render [-out FILE] [-dir DIR] [-init] [FILE]
       pellicle status lint [-path FILE]
       pellicle hook ` + strings.Join(hook.Names, "|") + `
       pellicle install [--dry-run] [--settings FILE]
       pellicle doctor [--settings FILE]
       pellicle uninstall [--dry-run] [--settings FILE]
       pellicle help | -h | --help
       pellicle --version
`

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, time.Now())) }

func run(args []string, stdinR io.Reader, stdout, stderr io.Writer, now time.Time) int {
	switch {
	case len(args) == 1 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help"):
		_, _ = fmt.Fprint(stdout, usage)
	case len(args) == 1 && (args[0] == "--version" || args[0] == "-v"):
		_, _ = fmt.Fprintln(stdout, buildVersion())
	case len(args) == 2 && args[0] == "values" && args[1] == "inject":
		if in.IsTerminal(stdinR) {
			// Run by hand at a terminal there is no hook input to wait for.
			stdinR = strings.NewReader("")
		}
		if err := inject(stdinR, stdout, values.Path(), os.Getenv("PELLICLE_VALUES_SKIP"), now); err != nil {
			// A SessionStart hook must never block a session: report and exit 0.
			_, _ = fmt.Fprintln(stderr, "pellicle:", err)
		}
	case (len(args) == 2 || len(args) == 3 && args[2] == "--json") && args[0] == "values" && args[1] == "list":
		items, err := values.Load(values.Path())
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "pellicle:", err)
			return 1
		}
		if len(args) == 3 {
			if items == nil {
				items = []values.Item{}
			}
			_ = json.NewEncoder(stdout).Encode(struct {
				values.File
				Path string `json:"path"`
			}{values.File{Version: 1, SetID: values.SetID(items), Items: items}, values.Path()})
			return 0
		}
		if len(items) == 0 {
			_, _ = fmt.Fprintln(stdout, "no values in", values.Path())
			return 0
		}
		_, _ = fmt.Fprintln(stdout, strings.TrimPrefix(values.Inject(items), values.Preamble+"\n"))
	case len(args) == 2 && args[0] == "values" && args[1] == "set":
		// The one writer: reads a change as JSON on stdin ({"changes":[{name,weight}],
		// "add":{...},"edit":[{name,rename,rule,over,unless}],"remove":[names]}),
		// applies it under a lock, prints what it did and the list after it.
		var c values.Change
		if in.IsTerminal(stdinR) {
			_, _ = fmt.Fprintln(stderr, "pellicle: values set reads a JSON change on stdin; pipe one in (see the README)")
			return 2
		}
		if err := in.Decode(stdinR, in.User, &c); err != nil {
			_, _ = fmt.Fprintln(stderr, "pellicle: change must be JSON on stdin:", err)
			return 2
		}
		r, err := values.Update(values.Path(), c)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "pellicle:", err)
			return 1
		}
		if r.Items == nil {
			r.Items = []values.Item{}
		}
		_ = json.NewEncoder(stdout).Encode(r)
		if len(r.Done) == 0 && len(r.Missed) > 0 {
			_, _ = fmt.Fprintln(stderr, "pellicle: nothing changed; not applied:", strings.Join(r.Missed, ", "))
			return 1
		}
	case len(args) == 2 && args[0] == "values" && args[1] == "restore":
		if err := values.Restore(values.Path()); err != nil {
			_, _ = fmt.Fprintln(stderr, "pellicle:", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "restored %s from %s (the file it replaced is now %s)\n", values.Path(), values.Path()+values.BackupSuffix, values.Path()+values.BackupSuffix)
	case len(args) >= 2 && args[0] == "status" && args[1] == "render":
		return render.Main(args[2:], stdinR, stdout, stderr)
	case len(args) >= 2 && args[0] == "status" && args[1] == "lint":
		return lint.Main(args[2:], stdout, stderr)
	case len(args) == 2 && args[0] == "hook":
		// A hook never fails and never waits on a terminal.
		if in.IsTerminal(stdinR) {
			stdinR = strings.NewReader("")
		}
		if !hook.Run(args[1], stdinR, stdout) {
			_, _ = fmt.Fprintf(stderr, "pellicle: no hook named %q (%s)\n", args[1], strings.Join(hook.Names, ", "))
			_, _ = fmt.Fprint(stderr, usage)
			return 1 // not 2: a hook exiting 2 blocks the tool call
		}
	case len(args) >= 1 && (args[0] == "install" || args[0] == "uninstall" || args[0] == "doctor"):
		return settingsCmd(args[0], args[1:], stdout, stderr, now)
	default:
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}
	return 0
}

type hookInput struct {
	CWD       string `json:"cwd"`
	Root      string `json:"session_root_dir"`
	SessionID string `json:"session_id"`
}

// project is the directory the skip list is matched against: the session's
// root when Claude Code sends one, else CLAUDE_PROJECT_DIR when it is an
// absolute path to a directory (neither moves on a shell `cd`), else the
// working directory.
func (h hookInput) project() string {
	if filepath.IsAbs(h.Root) {
		return h.Root
	}
	if dir := os.Getenv("CLAUDE_PROJECT_DIR"); hook.IsAbsDir(dir) {
		return dir
	}
	return h.CWD
}

func inject(r io.Reader, out io.Writer, path, skip string, now time.Time) error {
	var h hookInput
	_ = in.Decode(r, in.Hook, &h) // no input, or none in time: no cwd or session id
	dir := filepath.Dir(path)
	if _, err := os.Stat(filepath.Join(dir, "off")); err == nil {
		return nil
	}
	for _, s := range strings.Split(skip, ":") {
		if s != "" && strings.Contains(h.project(), s) {
			return nil
		}
	}
	items, outside, err := values.Check(path)
	if err != nil {
		// Say so in the session, not only on stderr, and still exit 0.
		note := "pellicle: values file unreadable: " + err.Error() + "; restore from values.json.bak (run `pellicle values restore`)"
		if e := emitContext(out, note); e != nil {
			return e
		}
		return err
	}
	if len(items) == 0 {
		return nil
	}
	logPath := filepath.Join(dir, "injected.jsonl")
	trimLog(logPath, maxLogBytes)
	if f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		rec := map[string]string{"at": now.Format(time.RFC3339), "session": h.SessionID, "cwd": h.CWD}
		if h.Root != "" {
			rec["session_root_dir"] = h.Root
		}
		line, _ := json.Marshal(rec)
		_, _ = f.Write(append(line, '\n'))
		_ = f.Close()
	}
	text := values.Inject(items)
	if outside {
		text += "\npellicle: " + values.OutsideNote + " (a hand edit or another tool); the list above is what is on disk now."
	}
	return emitContext(out, text)
}

func emitContext(out io.Writer, text string) error {
	return json.NewEncoder(out).Encode(map[string]any{
		"hookSpecificOutput": map[string]string{
			"hookEventName":     "SessionStart",
			"additionalContext": text,
		},
	})
}

// maxLogBytes is the size past which injected.jsonl is cut to its newest half.
const maxLogBytes = 1 << 20

// trimLog keeps the file at path bounded: over limit bytes, it keeps the
// newest limit/2 bytes, starting at a line boundary. Failures are ignored; the log is
// only a local record.
func trimLog(path string, limit int64) {
	fi, err := os.Stat(path)
	if err != nil || fi.Size() <= limit {
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if keep := int(limit / 2); len(b) > keep {
		b = b[len(b)-keep:]
	}
	if i := bytes.IndexByte(b, '\n'); i >= 0 {
		b = b[i+1:]
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".injected-*.jsonl")
	if err != nil {
		return
	}
	_, werr := tmp.Write(b)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp.Name(), 0o600)
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), path)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
	}
}

// isGoBuildPath reports whether bin sits in a go-build directory, where
// `go run` and `go test` put their binaries.
func isGoBuildPath(bin string) bool {
	for _, part := range strings.Split(filepath.ToSlash(bin), "/") {
		if strings.HasPrefix(part, "go-build") {
			return true
		}
	}
	return false
}

// claudeConfigDir is the folder Claude Code reads user settings from:
// CLAUDE_CONFIG_DIR when set, else ~/.claude.
func claudeConfigDir() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

// settingsCmd runs install, uninstall or doctor against Claude Code's user
// settings. The hooks all run this binary by its absolute path, so nothing
// depends on where a checkout lives.
func settingsCmd(name string, args []string, stdout, stderr io.Writer, now time.Time) int {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var dry *bool
	if name != "doctor" {
		dry = fs.Bool("dry-run", false, "print what would change, change nothing")
	}
	settings := fs.String("settings", filepath.Join(claudeConfigDir(), "settings.json"), "settings file")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return 2
	}
	fail := func(err error) int {
		_, _ = fmt.Fprintln(stderr, "pellicle:", err)
		return 1
	}
	bin, err := os.Executable()
	if err == nil {
		bin, err = filepath.EvalSymlinks(bin)
	}
	if err != nil {
		return fail(err)
	}
	if name != "doctor" && isGoBuildPath(bin) {
		_, _ = fmt.Fprintf(stderr, "pellicle: warning: %s is a temporary build; run `make install` and use the installed binary, or the hooks will point at nothing\n", bin)
	}
	want := install.Hooks(bin)
	switch name {
	case "doctor":
		return doctor(*settings, want, stdout, stderr)
	case "uninstall":
		got, err := install.Remove(*settings, want, now, *dry)
		if err != nil {
			return fail(err)
		}
		verb := "removed"
		if *dry {
			verb = "would remove"
		}
		report(stdout, verb, got)
		_, _ = fmt.Fprintf(stdout, "%s %d from %s; entries that differ from what install writes are kept\n", verb, len(got), *settings)
		return 0
	}
	var got []install.Hook
	if *dry {
		got, err = install.Plan(*settings, want)
	} else {
		got, err = install.Apply(*settings, want, now)
	}
	if err != nil {
		return fail(err)
	}
	verb := "added"
	if *dry {
		verb = "would add"
	}
	report(stdout, verb, got)
	if *dry {
		_, _ = fmt.Fprintf(stdout, "Would add %d hooks to %s (%d are already there).\n", len(got), *settings, len(want)-len(got))
		return 0
	}
	_, _ = fmt.Fprintf(stdout, "Added %d hooks to %s (%d were already there).\n", len(got), *settings, len(want)-len(got))
	_, _ = fmt.Fprint(stdout, nextSteps)
	return 0
}

const nextSteps = `
Next:
  1. Start a new Claude Code session: hooks and values load at session start.
  2. Opt a project in with ` + "`pellicle status render -init`" + ` in its directory,
     or set PELLICLE_ALL_PROJECTS=1 to run the status report in every git checkout.
  3. Create a first value with ` + "`pellicle values set`" + ` (the README has an example).
`

func report(stdout io.Writer, verb string, hooks []install.Hook) {
	for _, h := range hooks {
		m := ""
		if h.Matcher != "" {
			m = " [" + h.Matcher + "]"
		}
		_, _ = fmt.Fprintf(stdout, "%s %s%s: %s\n", verb, h.Event, m, h.Command)
	}
}

// hooksSwitch prints where Claude Code's disableAllHooks setting stands and
// reports whether it breaks pellicle beyond this project: true in user
// settings. Off
// in one project is a warning, since that is a choice a project can make.
func hooksSwitch(s install.Switch, stdout io.Writer) (broken bool) {
	const old = "; Claude Code before 2.1.353 lets the project's .claude/settings.json win instead"
	switch {
	case s.By == "":
		_, _ = fmt.Fprintln(stdout, "ok       hooks switch: disableAllHooks is not set")
	case s.Off && s.User:
		_, _ = fmt.Fprintf(stdout, "BROKEN   hooks switch: disableAllHooks is true in %s, so no pellicle hook runs in any project", s.By)
		if s.OldDiff {
			_, _ = fmt.Fprintf(stdout, " (it wins over %s%s)", strings.Join(s.Loses, ", "), old)
		}
		_, _ = fmt.Fprintln(stdout)
	case s.Off:
		_, _ = fmt.Fprintf(stdout, "WARNING  hooks switch: disableAllHooks is true in %s, so no pellicle hook runs in this project\n", s.By)
	case s.OldDiff:
		_, _ = fmt.Fprintf(stdout, "WARNING  hooks switch: disableAllHooks is false in %s and true in %s; the user setting wins, so hooks run here%s\n", s.By, strings.Join(s.Loses, ", "), old)
	default:
		_, _ = fmt.Fprintf(stdout, "ok       hooks switch: disableAllHooks is false in %s\n", s.By)
	}
	if s.UserOff && !s.User {
		// settings.local.json decides here; everywhere else the user file does.
		_, _ = fmt.Fprintf(stdout, "BROKEN   hooks switch: disableAllHooks is true in %s, so no pellicle hook runs in any project without its own .claude/settings.local.json\n", s.UserFile)
	}
	return s.UserOff
}

// doctor lists each hook as wired, wired through the old script, or missing,
// reads the disableAllHooks switch for the directory it runs in, and checks
// the values file parses. It returns 1 if anything is missing or broken.
func doctor(settings string, want []install.Hook, stdout, stderr io.Writer) int {
	states, err := install.Check(settings, want)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "pellicle:", err)
		return 1
	}
	bad := false
	for _, s := range states {
		label := s.Hook.Event
		if s.Hook.Matcher != "" {
			label += " [" + s.Hook.Matcher + "]"
		}
		switch {
		case s.Wired:
			_, _ = fmt.Fprintf(stdout, "ok       %-20s %s: wired\n", s.Hook.Name, label)
		case s.Legacy && s.Exists:
			_, _ = fmt.Fprintf(stdout, "ok       %-20s %s: wired through old script %s\n", s.Hook.Name, label, s.Path)
		case s.Legacy:
			bad = true
			_, _ = fmt.Fprintf(stdout, "BROKEN   %-20s %s: old script %s does not exist\n", s.Hook.Name, label, s.Path)
		default:
			bad = true
			_, _ = fmt.Fprintf(stdout, "MISSING  %-20s %s: run `pellicle install`\n", s.Hook.Name, label)
		}
	}
	cwd, _ := os.Getwd()
	if hooksSwitch(install.HooksSwitch(settings, cwd), stdout) {
		bad = true
	}
	if items, outside, err := values.Check(values.Path()); err != nil {
		bad = true
		_, _ = fmt.Fprintf(stdout, "BROKEN   values file %s: %v (restore with `pellicle values restore`)\n", values.Path(), err)
	} else {
		_, _ = fmt.Fprintf(stdout, "ok       values file %s: %d values\n", values.Path(), len(items))
		if outside {
			_, _ = fmt.Fprintf(stdout, "WARNING  %s (hand edits are fine; `pellicle values set` rewrites its set id)\n", values.OutsideNote)
		}
	}
	if bad {
		return 1
	}
	return 0
}
