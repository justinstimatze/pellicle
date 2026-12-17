package values

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func compact(r json.RawMessage) string {
	var b bytes.Buffer
	_ = json.Compact(&b, r)
	return b.String()
}

const handFile = `{"version":1,"owner":"me","items":[
 {"name":"A","weight":3,"rule":"a.","note":"keep me","extra":{"x":[1,2]}},
 {"name":"B","weight":2,"rule":"b.","tag":"t"}]}`

func put(t *testing.T, path, s string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateKeepsBackupWithSameMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "values.json")
	put(t, p, handFile, 0o640)
	if _, err := Update(p, Change{Remove: []string{"B"}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p + ".bak")
	if err != nil || string(b) != handFile {
		t.Fatalf("bak %q %v", b, err)
	}
	if fi, _ := os.Stat(p + ".bak"); fi.Mode().Perm() != 0o640 {
		t.Fatalf("bak mode %v", fi.Mode())
	}
	// A second update replaces the one copy with the file as it was before.
	prev, _ := os.ReadFile(p)
	if _, err := Update(p, Change{Add: &Item{Name: "C", Weight: 1, Rule: "c."}}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p + ".bak"); string(b) != string(prev) {
		t.Fatalf("bak is not the previous file: %s", b)
	}
}

func TestUpdatePreservesUnknownFields(t *testing.T) {
	p := filepath.Join(t.TempDir(), "values.json")
	put(t, p, handFile, 0o600)
	if _, err := Update(p, Change{Weights: []struct {
		Name   string `json:"name"`
		Weight int    `json:"weight"`
	}{{"A", 5}}, Add: &Item{Name: "C", Weight: 1, Rule: "c."}}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil || string(top["owner"]) != `"me"` {
		t.Fatalf("top-level field lost: %s", b)
	}
	var items []map[string]json.RawMessage
	_ = json.Unmarshal(top["items"], &items)
	if len(items) != 3 || string(items[0]["note"]) != `"keep me"` || compact(items[0]["extra"]) != `{"x":[1,2]}` || string(items[1]["tag"]) != `"t"` || string(items[0]["weight"]) != "5" {
		t.Fatalf("item fields lost: %s", b)
	}
	if _, bad := Update(p, Change{Edit: []Edit{{Name: "A", Rename: "A2"}}}); bad != nil {
		t.Fatal(bad)
	}
	b, _ = os.ReadFile(p)
	if !strings.Contains(string(b), `"keep me"`) {
		t.Fatalf("rename dropped fields: %s", b)
	}
}

func TestCheckDetectsOutsideWriter(t *testing.T) {
	p := filepath.Join(t.TempDir(), "values.json")
	put(t, p, handFile, 0o600) // no set_id
	if _, out, err := Check(p); err != nil || !out {
		t.Fatalf("missing set_id: outside=%v err=%v", out, err)
	}
	if _, err := Update(p, Change{Remove: []string{"B"}}); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := Check(p); out {
		t.Fatal("file written by Update reported as outside")
	}
	b, _ := os.ReadFile(p)
	put(t, p, strings.Replace(string(b), `"weight": 3`, `"weight": 4`, 1), 0o600)
	if _, out, _ := Check(p); !out {
		t.Fatal("hand edit not noticed")
	}
	if _, out, err := Check(filepath.Join(t.TempDir(), "none.json")); out || err != nil {
		t.Fatal("missing file is not an outside write")
	}
}

func TestRestoreSwapsBackup(t *testing.T) {
	p := filepath.Join(t.TempDir(), "values.json")
	put(t, p, handFile, 0o600)
	if err := Restore(p); err == nil {
		t.Fatal("restore without a backup succeeded")
	}
	if _, err := Update(p, Change{Remove: []string{"A", "B"}}); err != nil {
		t.Fatal(err)
	}
	emptied, _ := os.ReadFile(p)
	if err := Restore(p); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != handFile {
		t.Fatalf("not restored: %s", b)
	}
	if b, _ := os.ReadFile(p + ".bak"); string(b) != string(emptied) {
		t.Fatalf("current file not kept as .bak: %s", b)
	}
	put(t, p+".bak", "{nope", 0o600)
	if err := Restore(p); err == nil {
		t.Fatal("restored a backup that does not parse")
	}
}
