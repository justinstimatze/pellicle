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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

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

const usage = "usage: pellicle values inject|list [--json]|set\n       pellicle --version\n"

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, time.Now())) }

func run(args []string, stdin io.Reader, stdout, stderr io.Writer, now time.Time) int {
	switch {
	case len(args) == 1 && (args[0] == "--version" || args[0] == "-v"):
		_, _ = fmt.Fprintln(stdout, buildVersion())
	case len(args) == 2 && args[0] == "values" && args[1] == "inject":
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
			_ = json.NewEncoder(stdout).Encode(values.File{Version: 1, SetID: values.SetID(items), Items: items})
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
