// pellicle manages a person's standing values: tradeoffs learned from
// their corrections, given to Claude Code at session start.
//
//	pellicle values inject   SessionStart hook: reads the hook's JSON on stdin,
//	                         prints the values as additionalContext
//	pellicle values list     prints the values; --json for other tools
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

const usage = "usage: pellicle values inject|list [--json]\n       pellicle --version\n"

func main() {
	args := os.Args[1:]
	switch {
	case len(args) == 1 && (args[0] == "--version" || args[0] == "-v"):
		fmt.Println(buildVersion())
	case len(args) == 2 && args[0] == "values" && args[1] == "inject":
		if err := inject(os.Stdin, os.Stdout, values.Path(), os.Getenv("PELLICLE_VALUES_SKIP"), time.Now()); err != nil {
			// A SessionStart hook must never block a session: report and exit 0.
			fmt.Fprintln(os.Stderr, "pellicle:", err)
		}
	case (len(args) == 2 || len(args) == 3 && args[2] == "--json") && args[0] == "values" && args[1] == "list":
		items, err := values.Load(values.Path())
		if err != nil {
			fmt.Fprintln(os.Stderr, "pellicle:", err)
			os.Exit(1)
		}
		if len(args) == 3 {
			if items == nil {
				items = []values.Item{}
			}
			_ = json.NewEncoder(os.Stdout).Encode(values.File{Version: 1, SetID: values.SetID(items), Items: items})
			return
		}
		if len(items) == 0 {
			fmt.Println("no values in", values.Path())
			return
		}
		fmt.Println(strings.TrimPrefix(values.Inject(items), values.Preamble+"\n"))
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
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
