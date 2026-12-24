// Package testenv gives tests a clean environment: the settings a person
// exports for pellicle must not change what a test sees.
package testenv

import "os"

// vars are every environment variable pellicle reads (CLAUDE_PROJECT_DIR and
// CLAUDE_CONFIG_DIR are Claude Code's), plus the XDG ones that
// move its default paths and git's config lookup.
var vars = []string{
	"PELLICLE_ALL_PROJECTS", "PELLICLE_VALUES_SKIP", "PELLICLE_VALUES", "STALE_MINUTES",
	"CLAUDE_PROJECT_DIR", "CLAUDE_CONFIG_DIR",
	"XDG_DATA_HOME", "XDG_CONFIG_HOME",
}

// Clean unsets every variable in vars. Call it from TestMain.
func Clean() {
	for _, v := range vars {
		_ = os.Unsetenv(v)
	}
}
