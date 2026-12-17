// pellicle manages a person's standing values: tradeoffs learned from
// their corrections, given to Claude Code at session start.
//
//	pellicle values inject   SessionStart hook: reads the hook's JSON on stdin,
//	                         prints the values as additionalContext
//	pellicle values list     prints the values; --json for other tools
//	pellicle values set      applies a JSON change from stdin under a lock
//
// The values file is $PELLICLE_VALUES, else $XDG_DATA_HOME/pellicle/values.json.
// Injection is skipped while a file named "off" sits beside it, and for any
// working directory containing one of the colon-separated substrings in
// $PELLICLE_VALUES_SKIP. Each injection appends a line to injected.jsonl
// beside the values file.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/justinstimatze/pellicle/internal/install"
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

const usage = "usage: pellicle values inject|list [--json]|set\n       pellicle install [--dry-run] [--dir CHECKOUT] [--settings FILE]\n       pellicle --version\n"

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, time.Now())) }

func run(args []string, stdin io.Reader, stdout, stderr io.Writer, now time.Time) int {
	switch {
	case len(args) == 1 && (args[0] == "--version" || args[0] == "-v"):
		_, _ = fmt.Fprintln(stdout, buildVersion())
	case len(args) == 2 && args[0] == "values" && args[1] == "inject":
		if f, ok := stdin.(*os.File); ok {
			// Run by hand at a terminal there is no hook input to wait for.
			if fi, err := f.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
				stdin = strings.NewReader("")
			}
		}
		if err := inject(stdin, stdout, values.Path(), os.Getenv("PELLICLE_VALUES_SKIP"), now); err != nil {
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
		if err := json.NewDecoder(stdin).Decode(&c); err != nil {
			_, _ = fmt.Fprintln(stderr, "pellicle: change must be JSON:", err)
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
			_, _ = fmt.Fprintln(stderr, "pellicle: nothing changed; no value named", strings.Join(r.Missed, ", "))
			return 1
		}
	case len(args) >= 1 && args[0] == "install":
		return installCmd(args[1:], stdout, stderr, now)
	default:
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}
	return 0
}

type hookInput struct {
	CWD       string `json:"cwd"`
	SessionID string `json:"session_id"`
}

func inject(in io.Reader, out io.Writer, path, skip string, now time.Time) error {
	var h hookInput
	if b, err := io.ReadAll(in); err == nil && len(b) > 0 {
		_ = json.Unmarshal(b, &h)
	}
	dir := filepath.Dir(path)
	if _, err := os.Stat(filepath.Join(dir, "off")); err == nil {
		return nil
	}
	for _, s := range strings.Split(skip, ":") {
		if s != "" && strings.Contains(h.CWD, s) {
			return nil
		}
	}
	items, err := values.Load(path)
	if err != nil || len(items) == 0 {
		return err
	}
	if f, err := os.OpenFile(filepath.Join(dir, "injected.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		line, _ := json.Marshal(map[string]string{"at": now.Format(time.RFC3339), "session": h.SessionID, "cwd": h.CWD})
		_, _ = f.Write(append(line, '\n'))
		_ = f.Close()
	}
	return json.NewEncoder(out).Encode(map[string]any{
		"hookSpecificOutput": map[string]string{
			"hookEventName":     "SessionStart",
			"additionalContext": values.Inject(items),
		},
	})
}

// installCmd merges pellicle's hooks into Claude Code's user settings. The
// status hooks run from a checkout (they find render-status beside them);
// the values hook runs this binary.
func installCmd(args []string, stdout, stderr io.Writer, now time.Time) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dry := fs.Bool("dry-run", false, "print what would be added, change nothing")
	dir := fs.String("dir", "", "pellicle checkout holding the status-*.sh hooks (default: current directory)")
	home, _ := os.UserHomeDir()
	settings := fs.String("settings", filepath.Join(home, ".claude", "settings.json"), "settings file to merge into")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *dir == "" {
		*dir, _ = os.Getwd()
	}
	abs, err := filepath.Abs(*dir)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "pellicle:", err)
		return 1
	}
	if _, err := os.Stat(filepath.Join(abs, "status-fallback.sh")); err != nil {
		_, _ = fmt.Fprintf(stderr, "pellicle: %s is not a pellicle checkout (no status-fallback.sh); run from one or pass --dir\n", abs)
		return 1
	}
	if _, err := os.Stat(filepath.Join(abs, "render-status")); err != nil {
		_, _ = fmt.Fprintf(stderr, "pellicle: warning: no render-status in %s yet; run `make build` there, or the status hooks do nothing\n", abs)
	}
	bin, err := os.Executable()
	if err == nil {
		bin, err = filepath.EvalSymlinks(bin)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "pellicle:", err)
		return 1
	}
	if strings.Contains(bin, "go-build") || strings.HasPrefix(bin, os.TempDir()) {
		_, _ = fmt.Fprintf(stderr, "pellicle: warning: %s is a temporary build; run `make install` and install from the installed binary, or the values hook will point at nothing\n", bin)
	}
	want := install.Hooks(abs, bin)
	var got []install.Hook
	if *dry {
		got, err = install.Plan(*settings, want)
	} else {
		got, err = install.Apply(*settings, want, now)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "pellicle:", err)
		return 1
	}
	verb := "added"
	if *dry {
		verb = "would add"
	}
	for _, h := range got {
		m := ""
		if h.Matcher != "" {
			m = " [" + h.Matcher + "]"
		}
		_, _ = fmt.Fprintf(stdout, "%s %s%s: %s\n", verb, h.Event, m, h.Command)
	}
	_, _ = fmt.Fprintf(stdout, "%s %d, %d of %d were already in %s\n", verb, len(got), len(want)-len(got), len(want), *settings)
	return 0
}
