package lint

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
		{"over", write("b.json", `{"context":["`+long+`"]}`), 1, "context[0]: 25 words, budget 20", "1 field(s) over"},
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
