package lint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValuesCitations(t *testing.T) {
	dir := t.TempDir()
	vals := filepath.Join(dir, "values.json")
	if err := os.WriteFile(vals, []byte(`[{"name":"Keep scope simple","weight":3,"rule":"r"},{"name":"Pilot small first","weight":3,"rule":"p"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	in := filepath.Join(dir, "status-input.json")
	if err := os.WriteFile(in, []byte(`{"contributions":[
	  {"decision":"d","pushing":["keep scope simple: took the patch over the refactor"],"constraining":["Note: not a citation"],"durability":"provisional"},
	  {"decision":"e","pushing":["fast","Pilot small first: took 10 calls over 500"],"constraining":["Scope simplicity: took less over more"],"durability":"provisional"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := Load(in)
	if err != nil {
		t.Fatal(err)
	}
	_, got := Validate(d, vals)
	if len(got) != 2 {
		t.Fatalf("got %d problems: %+v", len(got), got)
	}
	if got[0].Label != "contributions[1].pushing[1]" || !strings.Contains(got[0].Line, "only the first factor is shown") {
		t.Errorf("first: %+v", got[0])
	}
	if got[1].Label != "contributions[1].constraining[0]" || !strings.Contains(got[1].Line, `closest: "Keep scope simple"`) {
		t.Errorf("second: %+v", got[1])
	}
	if _, none := Validate(d, filepath.Join(dir, "missing.json")); len(none) != 0 {
		t.Fatalf("no values file: %v", none)
	}
	if _, none := Validate(d, ""); len(none) != 0 {
		t.Fatalf("citations checked with no values path: %v", none)
	}
}
