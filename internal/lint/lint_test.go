package lint

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/justinstimatze/pellicle/internal/statusdata"
)

func TestMain_(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("w ", 25))
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	cases := []struct {
		name, file string
		code       int
		out, err   string
	}{
		{"clean", write("a.json", `{"context":["short"]}`), 0, "pellicle status lint: clean", ""},
		{"over", write("b.json", `{"context":["`+long+`"]}`), 1, "warning: context[0]: 25 words, budget 20", "1 warning(s)"},
		{"error", write("d.json", `{"contributions":[{"decision":"d","pushing":["p"],"constraining":[],"durability":"durable"}]}`), 1, "error: contributions[0].constraining is empty", "1 error(s)"},
		{"missing", filepath.Join(dir, "nope.json"), 1, "", "read "},
		{"bad json", write("c.json", `{`), 1, "", "parse "},
	}
	for _, c := range cases {
		var o, e bytes.Buffer
		if got := Main([]string{"-path", c.file}, &o, &e); got != c.code {
			t.Errorf("%s: exit %d, want %d", c.name, got, c.code)
		}
		if !strings.Contains(o.String(), c.out) || !strings.Contains(e.String(), c.err) {
			t.Errorf("%s: stdout %q stderr %q", c.name, o.String(), e.String())
		}
	}
}

func TestValidateSplitsErrorsFromWarnings(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("w ", 25))
	d := statusdata.StatusData{
		Context: []string{"REPLACE ME: fact"},
		Contributions: []statusdata.Contribution{
			{Decision: "old, hidden by the cap", Durability: "bad"},
			{Decision: "a", Pushing: []string{"p"}, Constraining: []string{"c"}, Durability: "durable"},
			{Decision: "b", Pushing: []string{"p"}, Constraining: []string{"c"}, Durability: "durable"},
			{Decision: "c", Pushing: []string{}, Constraining: []string{long}, Durability: "x"},
			{Decision: "d", Pushing: []string{"p"}, Constraining: []string{long}, Durability: "provisional"},
		},
	}
	errs, warns := Validate(d, "")
	var labels []string
	for _, e := range errs {
		labels = append(labels, e.Label)
	}
	want := "context[0] contributions[3].pushing contributions[3].durability"
	if got := strings.Join(labels, " "); got != want {
		t.Errorf("error labels %q, want %q", got, want)
	}
	if len(errs) > 0 && errs[1].Line != "contributions[3].pushing is empty; name at least one factor" {
		t.Errorf("line %q", errs[1].Line)
	}
	if len(warns) != 2 || warns[0].Kind != KindBudget {
		t.Errorf("warnings %+v", warns)
	}
}
