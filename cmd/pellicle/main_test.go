package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setup(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "values.json")
	if err := os.WriteFile(p, []byte(`[{"name":"A","weight":3,"rule":"a."}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func run(t *testing.T, path, skip, cwd string) string {
	t.Helper()
	var out bytes.Buffer
	if err := inject(strings.NewReader(`{"cwd":"`+cwd+`","session_id":"s1"}`), &out, path, skip, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestInjectWritesContextAndLog(t *testing.T) {
	p := setup(t)
	got := run(t, p, "", "/home/x/proj")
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
	if got := run(t, p, "work:/.cache/", "/home/x/work/repo"); got != "" {
		t.Fatalf("skip list ignored: %s", got)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "off"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := run(t, p, "", "/home/x/proj"); got != "" {
		t.Fatalf("off file ignored: %s", got)
	}
}
