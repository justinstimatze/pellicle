package values

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "values.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadBothShapes(t *testing.T) {
	arr := `[{"name":"A","weight":2,"rule":"a."},{"name":"B","weight":4,"rule":"b.","over":"speed","unless":"asked"}]`
	obj := `{"version":1,"items":` + arr + `}`
	for _, body := range []string{arr, obj} {
		items, err := Load(write(t, body))
		if err != nil || len(items) != 2 {
			t.Fatalf("Load(%s) = %v, %v", body, items, err)
		}
	}
}

func TestLoadMissingIsEmpty(t *testing.T) {
	items, err := Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || items != nil {
		t.Fatalf("got %v, %v", items, err)
	}
}

func TestLoadDropsInvalid(t *testing.T) {
	items, err := Load(write(t, `[{"name":"A","weight":9,"rule":"a."},{"name":"","weight":3,"rule":"b."},{"name":"C","weight":3,"rule":"c."}]`))
	if err != nil || len(items) != 1 || items[0].Name != "C" {
		t.Fatalf("got %v, %v", items, err)
	}
}

func TestInjectOrdersFirmestFirst(t *testing.T) {
	got := Inject([]Item{
		{Name: "Low", Weight: 2, Rule: "low."},
		{Name: "High", Weight: 5, Rule: "high.", Over: "speed", Unless: "asked"},
		{Name: "Low2", Weight: 2, Rule: "low2."},
	})
	want := Preamble + "\nValue set " + SetID([]Item{{Name: "Low", Weight: 2, Rule: "low."}, {Name: "High", Weight: 5, Rule: "high.", Over: "speed", Unless: "asked"}, {Name: "Low2", Weight: 2, Rule: "low2."}}) + ":\n- High (5/5): wins over speed; not when asked. high.\n- Low (2/5). low.\n- Low2 (2/5). low2."
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if !strings.HasPrefix(got, "This person's standing values") {
		t.Fatal("preamble missing")
	}
}
