package values

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func writeItems(t *testing.T, path string, items []Item) {
	t.Helper()
	b, _ := json.Marshal(items)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestApplyByNameReportsMissing(t *testing.T) {
	s := func(v string) *string { return &v }
	items := []Item{{Name: "Simple", Weight: 3, Rule: "r", Over: "polish"}, {Name: "Pilot", Weight: 2, Rule: "p"}}
	c := Change{Edit: []Edit{{Name: "simple", Rename: "Simple first", Over: s("")}}, Remove: []string{"Pilot", "Nope"}, Add: &Item{Name: "New", Weight: 9, Rule: "n"}}
	c.Weights = append(c.Weights, struct {
		Name   string `json:"name"`
		Weight int    `json:"weight"`
	}{"SIMPLE", 5})
	out, r := Apply(items, c)
	if len(out) != 2 || out[0].Name != "Simple first" || out[0].Weight != 5 || out[0].Over != "" || out[1].Weight != 5 {
		t.Fatalf("got %+v", out)
	}
	if len(r.Missed) != 1 || r.Missed[0] != "Nope" {
		t.Fatalf("missed %v", r.Missed)
	}
	if items[0].Name != "Simple" {
		t.Fatal("Apply changed its input")
	}
}

func TestUpdateWritesObjectThroughSymlinkAndRefusesBadFile(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.json")
	link := filepath.Join(dir, "values.json")
	writeItems(t, real, []Item{{Name: "A", Weight: 3, Rule: "a"}})
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(link, Change{Add: &Item{Name: "B", Weight: 2, Rule: "b"}}); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("symlink replaced by a file")
	}
	got, err := Load(real)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %v %v", got, err)
	}
	if err := os.WriteFile(real, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(link, Change{Add: &Item{Name: "C", Weight: 2, Rule: "c"}}); err == nil {
		t.Fatal("wrote over a file that does not parse")
	}
	if b, _ := os.ReadFile(real); string(b) != "{broken" {
		t.Fatal("bad file was changed")
	}
}

func TestUpdateParallelWritersLoseNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "values.json")
	writeItems(t, path, nil)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := Update(path, Change{Add: &Item{Name: string(rune('a' + i)), Weight: 3, Rule: "r"}}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	got, err := Load(path)
	if err != nil || len(got) != 20 {
		t.Fatalf("got %d items, err %v", len(got), err)
	}
}

func TestUpdateKeepsEntriesItCannotUse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "values.json")
	if err := os.WriteFile(path, []byte(`[{"name":"a","weight":9},{"name":"B","weight":3,"rule":"b"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Update(path, Change{Edit: []Edit{{Name: "B", Rename: "B2"}}})
	if err != nil || len(r.Items) != 1 || r.Items[0].Name != "B2" {
		t.Fatalf("result %+v err %v", r, err)
	}
	all, _ := loadAll(path)
	if len(all) != 2 || all[0].Name != "a" || all[0].Weight != 9 {
		t.Fatalf("on disk %+v", all)
	}
}

func TestApplyRefusesRenameToExistingName(t *testing.T) {
	items := []Item{{Name: "Simple", Weight: 3, Rule: "r"}, {Name: "Pilot", Weight: 2, Rule: "p"}}
	out, r := Apply(items, Change{Edit: []Edit{{Name: "Pilot", Rename: "simple"}, {Name: "Simple", Rename: "SIMPLE"}}})
	if out[1].Name != "Pilot" {
		t.Errorf("renamed onto an existing name: %+v", out)
	}
	if len(r.Missed) != 1 || out[0].Name != "SIMPLE" {
		t.Errorf("missed %v, items %+v", r.Missed, out)
	}
}
