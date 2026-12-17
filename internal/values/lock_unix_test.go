//go:build unix

package values

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUpdateGivesUpWhenLockIsHeld(t *testing.T) {
	path := filepath.Join(t.TempDir(), "values.json")
	writeItems(t, path, []Item{{Name: "A", Weight: 3, Rule: "r"}})
	unlock, err := lock(path + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	old := lockTimeout
	lockTimeout = 200 * time.Millisecond
	defer func() { lockTimeout = old }()
	start := time.Now()
	_, err = Update(path, Change{Remove: []string{"A"}})
	if err == nil || !strings.Contains(err.Error(), "try again") {
		t.Fatalf("want a clear timeout error, got %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("waited %v", time.Since(start))
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
