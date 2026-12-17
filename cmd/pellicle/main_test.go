package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justinstimatze/pellicle/internal/values"
)

func setup(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "values.json")
	if err := os.WriteFile(p, []byte(`[{"name":"A","weight":3,"rule":"a."}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func injectFor(t *testing.T, path, skip, cwd string) string {
	t.Helper()
	var out bytes.Buffer
	if err := inject(strings.NewReader(`{"cwd":"`+cwd+`","session_id":"s1"}`), &out, path, skip, time.Unix(0, 0)); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestInjectWritesContextAndLog(t *testing.T) {
	p := setup(t)
	got := injectFor(t, p, "", "/home/x/proj")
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
	if got := injectFor(t, p, "work:/.cache/", "/home/x/work/repo"); got != "" {
		t.Fatalf("skip list ignored: %s", got)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "off"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := injectFor(t, p, "", "/home/x/proj"); got != "" {
		t.Fatalf("off file ignored: %s", got)
	}
}

func TestRunListSetVersion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "values.json")
	t.Setenv("PELLICLE_VALUES", path)
	if err := os.WriteFile(path, []byte(`[{"name":"Simple","weight":3,"rule":"Keep it small."}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"values", "set"}, strings.NewReader(`{"edit":[{"name":"simple","unless":"asked for an audit"}],"add":{"name":"Pilot","weight":2,"rule":"Pilot first."},"remove":["Nope"]}`), &out, &errb, time.Now()); code != 0 {
		t.Fatalf("set exit %d: %s", code, errb.String())
	}
	var r values.Result
	if err := json.Unmarshal(out.Bytes(), &r); err != nil || len(r.Items) != 2 || r.Items[0].Unless != "asked for an audit" || len(r.Missed) != 1 {
		t.Fatalf("set result %+v %v", r, err)
	}
	out.Reset()
	if code := run([]string{"values", "list", "--json"}, nil, &out, &errb, time.Now()); code != 0 {
		t.Fatal("list --json failed")
	}
	var f values.File
	if err := json.Unmarshal(out.Bytes(), &f); err != nil || f.SetID != r.SetID || len(f.Items) != 2 || !strings.Contains(out.String(), `"path":`) {
		t.Fatalf("list --json %+v %v", f, err)
	}
	out.Reset()
	if code := run([]string{"values", "list"}, nil, &out, &errb, time.Now()); code != 0 || !strings.Contains(out.String(), "Value set "+r.SetID) {
		t.Fatalf("list: %q", out.String())
	}
	if code := run([]string{"values", "set"}, strings.NewReader(`{"remove":["Nope"]}`), &out, &errb, time.Now()); code != 1 {
		t.Fatal("a change that matched nothing exited 0")
	}
	if code := run([]string{"values", "set"}, strings.NewReader("not json"), &out, &errb, time.Now()); code != 2 {
		t.Fatal("bad change accepted")
	}
	if code := run([]string{"--version"}, nil, &out, &errb, time.Now()); code != 0 {
		t.Fatal("--version failed")
	}
	if code := run([]string{"nope"}, nil, &out, &errb, time.Now()); code != 2 {
		t.Fatal("unknown command accepted")
	}
}

func TestInjectNeverFailsOnABrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "values.json")
	t.Setenv("PELLICLE_VALUES", path)
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"values", "inject"}, strings.NewReader(`{"cwd":"/x"}`), &out, &errb, time.Now()); code != 0 || out.Len() != 0 || errb.Len() == 0 {
		t.Fatalf("code %d out %q err %q", code, out.String(), errb.String())
	}
}

func TestInstallDryRunThenApply(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "status-fallback.sh"), nil, 0o700); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(dir, "settings.json")
	var out, errb bytes.Buffer
	if code := run([]string{"install", "--dry-run", "--dir", dir, "--settings", settings}, nil, &out, &errb, time.Now()); code != 0 {
		t.Fatalf("dry run %d: %s", code, errb.String())
	}
	if _, err := os.Stat(settings); err == nil || strings.Count(out.String(), "would add") != 7 {
		t.Fatalf("dry run wrote or planned wrong: %s", out.String())
	}
	out.Reset()
	if code := run([]string{"install", "--dir", dir, "--settings", settings}, nil, &out, &errb, time.Now()); code != 0 || strings.Count(out.String(), "added") != 7 {
		t.Fatalf("install %d: %s %s", code, out.String(), errb.String())
	}
	out.Reset()
	_ = run([]string{"install", "--dir", dir, "--settings", settings}, nil, &out, &errb, time.Now())
	if !strings.Contains(out.String(), "added 0, 6 of 6 were already in") {
		t.Fatalf("second install: %s", out.String())
	}
	if code := run([]string{"install", "--dir", t.TempDir(), "--settings", settings}, nil, &out, &errb, time.Now()); code != 1 {
		t.Fatal("accepted a directory that is not a checkout")
	}
}
